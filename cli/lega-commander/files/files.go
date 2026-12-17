// Package files contains structures and methods for listing or deleting uploaded files.
package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/conf"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/requests"
	"github.com/buger/jsonparser"
)

// File structure represents uploaded File.
type File struct {
	FileName     string
	Size         int64
	ModifiedDate string
}

type FileListing struct {
	Files   []File
	HasNext bool
}

// FileManager interface provides method for managing uploaded files.
type FileManager interface {
	ListPage(inbox bool, page, perPage int) (*FileListing, error)
	ListFiles(inbox bool, page, perPage int, fetchAll bool) (*[]File, error)
	InboxHasFile(fileName string) (bool, error)
	DeleteFile(fileName string) error
}

type defaultFileManager struct {
	client requests.Client
}

const (
	// folderNotFoundCode is the problem+json code the proxy answers with when TSD has not created the user's folder yet.
	folderNotFoundCode  = "FOLDER_NOT_FOUND"
	defaultPerPageLimit = 1000
	maxPerPageLimit     = 10000
)

// Represents an error message to handle a missing or empty folder
type FolderNotFoundError struct {
	Msg string
}

// Returns the error message in FolderNotFoundError.
func (e *FolderNotFoundError) Error() string {
	return e.Msg
}

// NewFileManager constructs FileManager using requests.Client.
func NewFileManager(client *requests.Client) (FileManager, error) {
	fileManager := defaultFileManager{}
	if client != nil {
		fileManager.client = *client
	} else {
		fileManager.client = requests.NewClient(nil)
	}
	return fileManager, nil
}

func (fm defaultFileManager) ListPage(inbox bool, page, perPage int) (*FileListing, error) {
	return fm.listFiles(inbox, page, perPage, false, "")
}

// ListFiles method lists uploaded files.
func (fm defaultFileManager) ListFiles(
	inbox bool,
	page, perPage int,
	fetchAll bool,
) (*[]File, error) {
	listing, err := fm.listFiles(inbox, page, perPage, fetchAll, "")
	if err != nil {
		return nil, err
	}
	return &listing.Files, nil
}

// InboxHasFile reports whether the inbox holds a file named fileName. The proxy answers for that
// one file; a proxy that predates the fileName parameter ignores it and lists the whole inbox,
// which is searched instead. A folder TSD has not created yet holds no files; the proxy reports it
// as a 404 problem with the code FOLDER_NOT_FOUND. An older proxy answers a 403 naming a null
// listing both for that and for a TSD outage, so it stays an error.
func (fm defaultFileManager) InboxHasFile(fileName string) (bool, error) {
	inbox, err := fm.listFiles(true, 0, maxPerPageLimit, true, fileName)
	var folderNotFound *FolderNotFoundError
	if errors.As(err, &folderNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, file := range inbox.Files {
		if filepath.Base(file.FileName) == fileName {
			return true, nil
		}
	}
	return false, nil
}

func (fm defaultFileManager) listFiles(
	inbox bool,
	page, perPage int,
	fetchAll bool,
	fileName string,
) (*FileListing, error) {

	cfg := conf.NewConfiguration()

	user, pass := "", ""
	if inbox {
		user = cfg.GetCentralEGAUsername()
		pass = cfg.GetCentralEGAPassword()
	}

	var out []File
	requestPerPage := perPage
	current := page
	if requestPerPage <= 0 {
		requestPerPage = defaultPerPageLimit
	}
	if requestPerPage > maxPerPageLimit {
		return nil, fmt.Errorf("per-page cannot be greater than %d", maxPerPageLimit)
	}

	for {
		params := map[string]string{
			"inbox":    strconv.FormatBool(inbox),
			"page":     strconv.Itoa(current),
			"per_page": strconv.Itoa(requestPerPage),
		}
		if fileName != "" {
			params["fileName"] = fileName
		}
		resp, err := fm.client.DoRequest(
			http.MethodGet,
			cfg.GetLocalEGAInstanceURL()+"/files",
			nil,
			map[string]string{"Proxy-Authorization": "Bearer " + cfg.GetElixirAAIToken()},
			params,
			user, pass,
		)
		if err != nil {
			return nil, err
		}

		// Only the proxy's own code counts: a bare 404 can also be a wrong LOCAL_EGA_INSTANCE_URL or a gateway.
		if resp.StatusCode == http.StatusNotFound {
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil || !json.Valid(body) {
				return nil, errors.New(resp.Status)
			}
			if code, _ := jsonparser.GetString(body, "code"); code == folderNotFoundCode {
				if inbox {
					return nil, &FolderNotFoundError{Msg: "inbox folder not found"}
				}
				return nil, &FolderNotFoundError{Msg: "no files have been exported to you yet"}
			}
			return nil, errors.New(resp.Status)
		}
		if resp.StatusCode == http.StatusForbidden {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if strings.Contains(string(body), `"tsdFiles" is null`) {
				// Older proxies also return this for a TSD outage, so both listings must fail.
				if inbox {
					return nil, errors.New("Inbox Error: The user folder is empty or does not exist yet")
				}
				return nil, errors.New("outbox error: no data has been staged in the outbox yet")
			}
			return nil, errors.New("authentication error")
		}
		if resp.StatusCode != http.StatusOK {
			return nil, errors.New(resp.Status)
		}

		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		pageFiles := make([]File, 0)

		_, vt, _, err := jsonparser.Get(body)
		if err == nil && vt == jsonparser.Array {
			// Case 1: proxy returns simple string array ["fileA", "fileB"]
			jsonparser.ArrayEach(body, func(v []byte, _ jsonparser.ValueType, _ int, _ error) {
				name, _ := jsonparser.GetString(v, "fileName")
				size, _ := jsonparser.GetInt(v, "size")
				date, _ := jsonparser.GetString(v, "modifiedDate")
				pageFiles = append(pageFiles, File{name, size, date})
			})
		} else {
			// Case 2: proxy returns wrapped objects {"files":[{...}, {...}]}
			jsonparser.ArrayEach(body, func(v []byte, _ jsonparser.ValueType, _ int, _ error) {
				name, _ := jsonparser.GetString(v, "fileName")
				size, _ := jsonparser.GetInt(v, "size")
				date, _ := jsonparser.GetString(v, "modifiedDate")
				pageFiles = append(pageFiles, File{name, size, date})
			}, "files")
		}

		next, err := jsonparser.GetString(body, "page")
		hasNext := next != ""
		if errors.Is(err, jsonparser.KeyPathNotFoundError) {
			hasNext = len(pageFiles) >= requestPerPage
		} else if err != nil && !errors.Is(err, jsonparser.NullValueError) {
			return nil, err
		}

		out = append(out, pageFiles...)
		if !fetchAll || !hasNext {
			return &FileListing{Files: out, HasNext: hasNext}, nil
		}
		current++
	}
}

// DeleteFiles method deletes uploaded file by its name.
func (rm defaultFileManager) DeleteFile(fileName string) error {
	configuration := conf.NewConfiguration()
	response, err := rm.client.DoRequest(http.MethodDelete,
		configuration.GetLocalEGAInstanceURL()+"/files",
		nil,
		map[string]string{"Proxy-Authorization": "Bearer " + configuration.GetElixirAAIToken()},
		map[string]string{"fileName": fileName},
		configuration.GetCentralEGAUsername(),
		configuration.GetCentralEGAPassword())
	if err != nil {
		return err
	}
	if response.StatusCode != 200 {
		return errors.New(response.Status)
	}
	return nil
}
