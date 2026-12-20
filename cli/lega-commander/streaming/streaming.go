// Package streaming contains structure and methods for uploading and downloading files from LocalEGA instance.
package streaming

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/conf"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/files"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/requests"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/resuming"
	"github.com/buger/jsonparser"
	"github.com/cheggaaa/pb/v3"
	"github.com/golang-jwt/jwt"
	"github.com/logrusorgru/aurora/v4"
	"github.com/neicnordic/crypt4gh/model/headers"
)

type FileEntry struct {
	FileName     string  `json:"fileName"`
	Size         int64   `json:"size"`
	ModifiedDate string  `json:"modifiedDate"`
	Href         string  `json:"href"`
	Exportable   bool    `json:"exportable"`
	Reason       *string `json:"reason"`
	MimeType     string  `json:"mimeType"`
	Owner        string  `json:"owner"`
}

// Streamer interface provides methods for uploading and downloading files from LocalEGA instance.
type Streamer interface {
	Upload(path string, resume, straight, noDuplicateCheck bool) error
	uploadFolder(folder *os.File, resume, straight, noDuplicateCheck bool) error
	uploadFile(file *os.File, stat os.FileInfo, uploadID *string, offset int64, startChunk int64, noDuplicateCheck bool) error
	Download(fileName string, straight bool) error
	DownloadFiles(fileList *[]files.File, straight bool) error
}

type defaultStreamer struct {
	client            requests.Client
	fileManager       files.FileManager
	resumablesManager resuming.ResumablesManager
	tsd_token         string
	claims            jwt.MapClaims
}
type ResponseJson struct {
	// defining token response that comes from tsd proxy
	StatusCode int    `json:"statusCode"`
	StatusText string `json:"statusText"`
	Token      string `json:"token"`
}

func NewStreamer(client *requests.Client, fileManager files.FileManager, resumablesManager resuming.ResumablesManager, straight bool) (Streamer, error) {
	streamer := defaultStreamer{}
	if client != nil {
		streamer.client = *client
	} else {
		streamer.client = requests.NewClient(nil)
	}
	if fileManager != nil {
		streamer.fileManager = fileManager
	} else {
		newFileManager, err := files.NewFileManager(&streamer.client)
		if err != nil {
			return nil, err
		}
		streamer.fileManager = newFileManager
	}
	if resumablesManager != nil {
		streamer.resumablesManager = resumablesManager
	} else {
		newResumablesManager, err := resuming.NewResumablesManager(&streamer.client)
		if err != nil {
			return nil, err
		}
		streamer.resumablesManager = newResumablesManager
	}
	configuration := conf.NewConfiguration()
	var err error
	if straight {
		streamer.tsd_token, streamer.claims, err = streamer.getTSDtoken(configuration)
	}
	if err != nil {
		return nil, err
	}
	return streamer, nil
}

// Upload method uploads file or folder to LocalEGA.
func (s defaultStreamer) Upload(path string, resume, straight, noDuplicateCheck bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return err
	}
	if stat.IsDir() {
		return s.uploadFolder(file, resume, straight, noDuplicateCheck)
	}
	if resume {
		fileName := filepath.Base(file.Name())
		resumablesList, err := s.resumablesManager.ListResumables()
		if err != nil {
			return err
		}
		for _, resumable := range *resumablesList {
			if resumable.Name == fileName {
				if !straight {
					return s.uploadFile(file, stat, &resumable.ID, resumable.Size, resumable.Chunk, noDuplicateCheck)
				} else {
					return s.uploadFileWithoutProxy(file, stat, &resumable.ID, resumable.Size, resumable.Chunk, noDuplicateCheck)
				}

			}
		}
		return nil
	}
	if !straight {
		return s.uploadFile(file, stat, nil, 0, 1, noDuplicateCheck)
	} else {
		return s.uploadFileWithoutProxy(file, stat, nil, 0, 1, noDuplicateCheck)
	}
}

func (s defaultStreamer) uploadFolder(folder *os.File, resume, straight, noDuplicateCheck bool) error {
	var warnings []string

	entries, err := folder.Readdir(-1)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		entryPath, err := filepath.Abs(filepath.Join(folder.Name(), entry.Name()))
		if err != nil {
			return err
		}
		if entry.IsDir() {
			subdir, err := os.Open(entryPath)
			if err != nil {
				return err
			}
			defer subdir.Close()
			err = s.uploadFolder(subdir, resume, straight, noDuplicateCheck)
			if err != nil {
				return err
			}
			continue
		}

		err = s.Upload(entryPath, resume, straight, noDuplicateCheck)
		if err != nil {
			errMsg := err.Error()
			if strings.Contains(errMsg, "is already in the inbox") {
				warnings = append(warnings,
					fmt.Sprintf("Skipped %s: already in the inbox", entry.Name()))
				continue
			}
			return err
		}
	}
	if len(warnings) > 0 {
		fmt.Println(aurora.Yellow("WARNING: Some files were skipped:"))
		for _, w := range warnings {
			fmt.Println(aurora.Yellow("  - " + w))
		}
	}
	return nil
}

func containsIgnoreCase(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

func (s defaultStreamer) uploadFile(file *os.File, stat os.FileInfo, uploadID *string, offset, startChunk int64, noDuplicateCheck bool) error {
	fileName := filepath.Base(file.Name())
	var err error

	// Check the inbox first to avoid accidental overwrites
	if !noDuplicateCheck {
		inInbox, err := s.fileManager.InboxHasFile(fileName)
		if err != nil {
			fmt.Println("Could not read previous uploaded files, this is ok if it's your first upload")
		} else if inInbox {
			return fmt.Errorf(
				"File %s is already in the inbox.\n"+
					"If you want to replace it, remove it first using:\n"+
					"  lega-commander inbox -d %s",
				file.Name(),
				fileName,
			)
		}
	}

	// Make sure the file to be uploaded is a crypt4gh encrypted file
	if err = isCrypt4GHFile(file); err != nil {
		return err
	}

	totalSize := stat.Size()
	fmt.Println(aurora.Blue("Uploading file: " + file.Name() + " (" + strconv.FormatInt(totalSize, 10) + " bytes)"))
	bar := pb.StartNew(100)
	bar.SetTotal(totalSize)
	bar.SetCurrent(offset)
	bar.Start()
	configuration := conf.NewConfiguration()
	hashFunction := sha256.New()
	_, err = file.Seek(offset, 0)
	if err != nil {
		return err
	}
	buffer := make([]byte, configuration.GetChunkSize()*1024*1024)
	for i := startChunk; true; i++ {
		read, err := file.Read(buffer)
		if err != nil {
			if err != io.EOF {
				return err
			}
			break
		}
		chunk := buffer[:read]
		hashFunction.Write(chunk)
		sum := md5.Sum(chunk)
		params := map[string]string{
			"chunk": strconv.FormatInt(i, 10),
			"md5":   hex.EncodeToString(sum[:16])}
		if i != 1 && uploadID != nil {
			params["uploadId"] = *uploadID
		}
		response, err := s.client.DoRequest(http.MethodPatch,
			configuration.GetLocalEGAInstanceURL()+"/stream/"+url.QueryEscape(fileName),
			bytes.NewReader(chunk),
			map[string]string{"Proxy-Authorization": "Bearer " + configuration.GetElixirAAIToken()},
			params,
			configuration.GetCentralEGAUsername(),
			configuration.GetCentralEGAPassword())
		if err != nil {
			return err
		}
		if response.StatusCode != 200 {
			return errors.New(response.Status)
		}
		body, err := io.ReadAll(response.Body)
		if err != nil {
			return err
		}
		err = response.Body.Close()
		if err != nil {
			return err
		}
		if uploadID == nil {
			uploadID = new(string)
		}
		*uploadID, err = jsonparser.GetString(body, "id")
		if err != nil {
			return err
		}
		bar.SetCurrent(int64(read)*(i-startChunk+1) + offset)
	}
	bar.SetCurrent(totalSize)
	checksum := hex.EncodeToString(hashFunction.Sum(nil))
	fmt.Println("Assembling the uploaded parts of the file together in order to build it! Duration varies based on filesize.")
	if uploadID == nil {
		return errors.New("uploadID is nil at the finalization step")
	}
	response, err := s.client.DoRequest(http.MethodPatch,
		configuration.GetLocalEGAInstanceURL()+"/stream/"+url.QueryEscape(fileName),
		nil,
		map[string]string{"Proxy-Authorization": "Bearer " + configuration.GetElixirAAIToken()},
		map[string]string{"uploadId": *uploadID,
			"chunk":    "end",
			"fileSize": strconv.FormatInt(totalSize, 10),
			"sha256":   checksum},
		configuration.GetCentralEGAUsername(),
		configuration.GetCentralEGAPassword())
	if err != nil {
		return err
	}
	if response.StatusCode != 200 {
		return errors.New(response.Status)
	}
	err = response.Body.Close()
	if err != nil {
		return err
	}
	bar.Finish()
	return nil
}

func isCrypt4GHFile(file *os.File) error {
	_, err := headers.ReadHeader(file)
	if err != nil {
		return errors.New(file.Name() + ": " + err.Error())
	}
	err = file.Close()
	if err != nil {
		return err
	}
	reopenedFile, err := os.Open(file.Name())
	if err != nil {
		return err
	}
	*file = *reopenedFile
	return err
}

// Download method downloads file from LocalEGA.
func (s defaultStreamer) Download(fileName string, straight bool) error {
	if fileExists(fileName) {
		return errors.New("File " + fileName + " exists locally, aborting.")
	}
	// Backend pagination is 0-based; start at page=0
	filesList, err := s.fileManager.ListFiles(
		false,
		0,
		10000,
		true,
	)
	if err != nil {
		return err
	}
	found := false
	fileSize := int64(0)
	for _, exportedFile := range *filesList {
		if fileName == filepath.Base(exportedFile.FileName) {
			found = true
			fileSize = exportedFile.Size
			break
		}
	}
	if !found {
		return errors.New("File " + fileName + " not found in the outbox.")
	}
	return s.downloadFile(fileName, fileSize, straight)
}

// DownloadFiles downloads every file of a listing produced by FileManager.ListFiles,
// reusing the name and size each listing entry carries so the outbox listing is
// requested once instead of once per file.
func (s defaultStreamer) DownloadFiles(fileList *[]files.File, straight bool) error {
	for _, exportedFile := range *fileList {
		if err := s.downloadFile(exportedFile.FileName, exportedFile.Size, straight); err != nil {
			return fmt.Errorf("downloading %s: %w", exportedFile.FileName, err)
		}
	}
	return nil
}

// downloadFile downloads fileName, whose outbox size fileSize spares a listing request.
func (s defaultStreamer) downloadFile(fileName string, fileSize int64, straight bool) error {
	if fileExists(fileName) {
		return errors.New("File " + fileName + " exists locally, aborting.")
	}
	configuration := conf.NewConfiguration()
	var endpoint string
	var headers, params map[string]string
	if straight {
		user, ok := s.claims["user"].(string)
		if !ok || user == "" {
			return errors.New("TSD token is missing the user claim")
		}
		endpoint = configuration.GetTSDOutboxURL() + "/" + url.PathEscape(user) + "/files/" + url.PathEscape(fileName)
		headers = map[string]string{"Authorization": "Bearer " + s.tsd_token}
	} else {
		endpoint = configuration.GetLocalEGAInstanceURL() + "/stream/" + url.QueryEscape(fileName)
		headers = map[string]string{"Proxy-Authorization": "Bearer " + configuration.GetElixirAAIToken()}
		params = map[string]string{"fileName": fileName}
	}
	response, err := s.client.DoRequest(http.MethodGet, endpoint, nil, headers, params, "", "")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New(response.Status)
	}

	file, err := os.OpenFile(fileName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		return err
	}
	fmt.Println(aurora.Blue("Downloading file: " + file.Name() + " (" + strconv.FormatInt(fileSize, 10) + " bytes)"))
	bar := pb.Start64(fileSize)
	defer bar.Finish()
	_, copyErr := io.Copy(file, bar.NewProxyReader(response.Body))
	closeErr := file.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		os.Remove(fileName)
		return err
	}
	return nil
}

func fileExists(fileName string) bool {
	info, err := os.Stat(fileName)
	if os.IsNotExist(err) {
		return false
	}
	return !info.IsDir()
}

func extractClaims(response *http.Response) (string, jwt.MapClaims, error) {
	if response.StatusCode != 200 {
		return "", nil, errors.New(response.Status)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", nil, err
	}

	var respjson ResponseJson
	err = json.Unmarshal(body, &respjson)
	if err != nil {
		return "", nil, err
	}
	err = response.Body.Close()
	if err != nil {
		return "", nil, err
	}

	claims := jwt.MapClaims{}
	jwt.ParseWithClaims(respjson.Token, claims, func(token *jwt.Token) (interface{}, error) {
		return []byte(""), nil
	})
	return respjson.Token, claims, nil
}

func (s defaultStreamer) getTSDtoken(c conf.Configuration) (string, jwt.MapClaims, error) {
	fmt.Println("asking for tsd connection details from lifesc token exchange endpoint...")

	configuration := conf.NewConfiguration()
	project := configuration.GetTSDProjectName()
	url := configuration.GetTSDproxyURL() + "/v1/" + project + "/auth/lifesc/token?type=elixir"

	body := strings.NewReader(fmt.Sprintf(`{"idtoken":"%s"}`, c.GetElixirAAIToken()))

	response, err := s.client.DoRequest(
		http.MethodPost,
		url,
		body,
		map[string]string{"Content-Type": "application/json"},
		nil,
		"",
		"",
	)
	if err != nil {
		return "", nil, err
	}
	return extractClaims(response)
}

func (s *defaultStreamer) uploadFileWithoutProxy(file *os.File, stat os.FileInfo, uploadID *string, offset, startChunk int64, noDuplicateCheck bool) error {
	fileName := filepath.Base(file.Name())
	var err error

	if !noDuplicateCheck {
		inInbox, err := s.fileManager.InboxHasFile(fileName)
		if err != nil {
			return err
		}
		if inInbox {
			return errors.New("File " + file.Name() + " is already uploaded. Please, remove it from the Inbox first: lega-commander inbox -d " + fileName)
		}
	}
	configuration := conf.NewConfiguration()
	streamurl := configuration.ConcatenateURLPartsToString(
		[]string{
			configuration.GetTSDURL(), s.claims["user"].(string), "files", url.QueryEscape(fileName),
		},
	)
	if err = isCrypt4GHFile(file); err != nil {
		return err
	}
	totalSize := stat.Size()
	fmt.Println(aurora.Blue("Uploading file: " + file.Name() + " (" + strconv.FormatInt(totalSize, 10) + " bytes)"))
	bar := pb.StartNew(100)
	bar.SetTotal(totalSize)
	bar.SetCurrent(offset)
	bar.Start()

	_, err = file.Seek(offset, 0)
	if err != nil {
		return err
	}
	buffer := make([]byte, configuration.GetChunkSize()*1024*1024)
	hashFunction := sha256.New()
	for i := startChunk; true; i++ {
		read, err := file.Read(buffer)
		if err != nil {
			if err != io.EOF {
				return err
			}
			break
		}
		chunk := buffer[:read]
		hashFunction.Write(chunk)
		if err != nil {
			return err
		}
		var response *http.Response
		if i != 1 {
			response, err = s.client.DoRequest(http.MethodPatch,
				streamurl,
				bytes.NewReader(chunk),
				map[string]string{"Authorization": "Bearer " + s.tsd_token},
				map[string]string{"id": *uploadID, "chunk": strconv.FormatInt(i, 10)},
				"",
				"")
		} else {
			response, err = s.client.DoRequest(http.MethodPatch,
				streamurl,
				bytes.NewReader(chunk),
				map[string]string{"Authorization": "Bearer " + s.tsd_token},
				map[string]string{"chunk": "1"},
				"",
				"")
		}
		if err != nil {
			return err
		}
		if !(response.StatusCode == 200 || response.StatusCode == 201) {
			return errors.New(response.Status)
		}
		body, err := io.ReadAll(response.Body)
		if err != nil {
			return err
		}
		err = response.Body.Close()
		if err != nil {
			return err
		}
		if uploadID == nil {
			uploadID = new(string)
		}
		*uploadID, err = jsonparser.GetString(body, "id")
		if err != nil {
			return err
		}
		bar.SetCurrent(int64(read)*(i-startChunk+1) + offset)
	}
	bar.SetCurrent(totalSize)
	fmt.Println("assembling different parts of file together in order to make it! Duration varies based on filesize.")
	response, err := s.client.DoRequest(http.MethodPatch,
		streamurl,
		nil,
		map[string]string{"Authorization": "Bearer " + s.tsd_token},
		map[string]string{"id": *uploadID, "chunk": "end"},
		"",
		"")
	if err != nil {
		return err
	}
	if !(response.StatusCode == 200 || response.StatusCode == 201) {
		return errors.New(response.Status)
	}
	err = response.Body.Close()
	if err != nil {
		return err
	}
	bar.Finish()

	checksum := hex.EncodeToString(hashFunction.Sum(nil))
	notifyResp, err := s.client.DoRequest(
		http.MethodPost,
		configuration.GetLocalEGAInstanceURL()+"/stream/"+url.QueryEscape(fileName)+"/notify",
		nil,
		map[string]string{"Proxy-Authorization": "Bearer " + configuration.GetElixirAAIToken()},
		map[string]string{
			"fileSize": strconv.FormatInt(totalSize, 10),
			"sha256":   checksum,
		},
		configuration.GetCentralEGAUsername(),
		configuration.GetCentralEGAPassword(),
	)
	if err != nil {
		return fmt.Errorf("upload succeeded but pipeline notification failed: %w", err)
	}
	defer notifyResp.Body.Close()
	if notifyResp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(notifyResp.Body)
		return fmt.Errorf(
			"upload succeeded but pipeline notification failed (%d): %s",
			notifyResp.StatusCode, string(respBody))
	}

	return nil
}
