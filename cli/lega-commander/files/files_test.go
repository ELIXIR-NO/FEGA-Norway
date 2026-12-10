package files

import (
	"errors"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/requests"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type mockClient struct {
}

func (mockClient) DoRequest(method, url string, _ io.Reader, _, params map[string]string, _, _ string) (*http.Response, error) {
	// LIST  ----------------------------------------------------------------
	if strings.HasSuffix(url, "/files") && method == http.MethodGet {
		if p := params["page"]; p == "1" {
			var body io.ReadCloser
			if params["inbox"] == "" || params["inbox"] == "true" {
				body = io.NopCloser(strings.NewReader(`{"files":[{"fileName":"test.enc","size":100,"modifiedDate":"2010"}]}`))
			} else {
				body = io.NopCloser(strings.NewReader(`{"files":[{"fileName":"test2.enc","size":100,"modifiedDate":"2010"}]}`))
			}
			return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
		} else {
			body := io.NopCloser(strings.NewReader(`{"files":[]}`))
			return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
		}
	}
	// DELETE
	if strings.HasSuffix(url, "/files") && method == http.MethodDelete {

		if params["inbox"] == "false" {
			return &http.Response{StatusCode: http.StatusInternalServerError}, nil
		}
		if params["fileName"] == "test.enc" {
			return &http.Response{StatusCode: http.StatusOK}, nil
		}
		return &http.Response{StatusCode: http.StatusInternalServerError}, nil
	}
	if method == http.MethodPatch && strings.Contains(url, "/stream/") {
		body := io.NopCloser(strings.NewReader(`{"id":"mock-upload-id"}`))
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	}
	return nil, nil
}

func TestListFilesInbox(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")
	var client requests.Client = mockClient{}
	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Error(err)
	}
	fileList, err := fileManager.ListFiles(true, 1, 50000, true)
	if err != nil {
		t.Error(err)
	}
	if fileList == nil || len(*fileList) != 1 {
		t.Error()
	}
	file := (*fileList)[0]
	if file.FileName != "test.enc" {
		t.Errorf("FileName: %s (expected: test.enc)", file.FileName)
	}

	if file.Size != 0 && file.Size != 100 {
		t.Errorf("Size: %d (expected: 0 or 100)", file.Size)
	}
	if file.ModifiedDate != "" && file.ModifiedDate != "2010" {
		t.Errorf("ModifiedDate: %s (expected: '' or 2010)", file.ModifiedDate)
	}

}

func TestListFilesOutbox(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")
	var client requests.Client = mockClient{}
	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Error(err)
	}
	fileList, err := fileManager.ListFiles(false, 1, 50000, false)
	if err != nil {
		t.Error(err)
	}
	if fileList == nil || len(*fileList) != 1 {
		t.Error()
	}
	file := (*fileList)[0]
	if file.FileName != "test2.enc" || file.Size != 100 || file.ModifiedDate != "2010" {
		t.Errorf("File: %+v (expected: test2.enc, 100, 2010)", file)
	}
}

func TestDeleteInboxFile200(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")
	var client requests.Client = mockClient{}
	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Error(err)
	}
	err = fileManager.DeleteFile("test.enc")
	if err != nil {
		t.Error(err)
	}
}

func TestDeleteInboxFile500(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")
	var client requests.Client = mockClient{}
	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Error(err)
	}
	err = fileManager.DeleteFile("12")
	if err == nil {
		t.Error(err)
	}
}

type staticClient struct {
	status int
	body   string
}

func (c staticClient) DoRequest(_, _ string, _ io.Reader, _, _ map[string]string, _, _ string) (*http.Response, error) {
	return &http.Response{
		StatusCode: c.status,
		Status:     http.StatusText(c.status),
		Body:       io.NopCloser(strings.NewReader(c.body)),
	}, nil
}

func listWith(t *testing.T, inbox bool, status int, body string) (*[]File, error) {
	t.Helper()
	t.Setenv("CENTRAL_EGA_USERNAME", "user")
	t.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	t.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	t.Setenv("ELIXIR_AAI_TOKEN", "token")
	var client requests.Client = staticClient{status: status, body: body}
	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Fatal(err)
	}
	return fileManager.ListFiles(inbox, 0, 100, false)
}

const folderNotFoundProblem = `{"title":"Folder not found","status":404,` +
	`"detail":"The folder does not exist yet: no file has been placed in it.","code":"FOLDER_NOT_FOUND","requestId":"r1"}`

// legacyNullListing is how a proxy before the error codes answers any failed listing.
const legacyNullListing = `Cannot invoke "java.util.List.size()" because "tsdFiles" is null`

func TestListFilesOutboxFolderNotCreatedYet(t *testing.T) {
	fileList, err := listWith(t, false, http.StatusNotFound, folderNotFoundProblem)
	var notFound *FolderNotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("error: %v (expected: FolderNotFoundError)", err)
	}
	if fileList != nil {
		t.Errorf("fileList: %+v (expected: nil)", fileList)
	}
	if notFound.Error() != "no files have been exported to you yet" {
		t.Errorf("message: %q", notFound.Error())
	}
}

func TestListFilesInboxFolderNotCreatedYet(t *testing.T) {
	fileList, err := listWith(t, true, http.StatusNotFound, folderNotFoundProblem)
	var notFound *FolderNotFoundError
	if fileList != nil || !errors.As(err, &notFound) || notFound.Error() != "inbox folder not found" {
		t.Fatalf("ListFiles() = (%v, %T: %v), want nil and inbox FolderNotFoundError", fileList, err, err)
	}
}

func TestListFilesFailuresStayErrors(t *testing.T) {
	t.Run("inbox", func(t *testing.T) { checkListFailures(t, true) })
	t.Run("outbox", func(t *testing.T) { checkListFailures(t, false) })
}

func checkListFailures(t *testing.T, inbox bool) {
	t.Helper()
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"404 without a body", http.StatusNotFound, ""},
		{"404 with a truncated body", http.StatusNotFound, `{"code":"FOLDER_NOT_FOUND"`},
		{"404 from a gateway", http.StatusNotFound, "<html>404 Not Found</html>"},
		{"404 with another code", http.StatusNotFound, `{"status":404,"code":"FILE_NOT_FOUND"}`},
		{"404 naming the folder only in its text", http.StatusNotFound, `{"status":404,"detail":"FOLDER_NOT_FOUND"}`},
		{"401", http.StatusUnauthorized, `{"status":401,"code":"ELIXIR_AAI_TOKEN_INVALID"}`},
		{"403 without a body", http.StatusForbidden, ""},
		{"403 carrying the folder code", http.StatusForbidden, `{"status":403,"code":"FOLDER_NOT_FOUND"}`},
		{"403 from an older proxy with a null listing", http.StatusForbidden, legacyNullListing},
		{"500", http.StatusInternalServerError, ""},
		{"502", http.StatusBadGateway, `{"status":502,"code":"UPSTREAM_FAILED"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fileList, err := listWith(t, inbox, c.status, c.body)
			if err == nil {
				t.Fatalf("fileList: %+v (expected: an error)", fileList)
			}
			var notFound *FolderNotFoundError
			if errors.As(err, &notFound) {
				t.Errorf("error: FolderNotFoundError (expected: a failure)")
			}
			if err.Error() == "" {
				t.Error("error has no message")
			}
		})
	}
}
