package files

import (
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/requests"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
)

type mockClient struct {
	listResponse *http.Response
}

func (c mockClient) DoRequest(method, url string, _ io.Reader, _, params map[string]string, _, _ string) (*http.Response, error) {
	// LIST  ----------------------------------------------------------------
	if strings.HasSuffix(url, "/files") && method == http.MethodGet {
		if c.listResponse != nil {
			return c.listResponse, nil
		}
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

func TestListFilesInboxErrors(t *testing.T) {
	t.Setenv("CENTRAL_EGA_USERNAME", "user")
	t.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	t.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	t.Setenv("ELIXIR_AAI_TOKEN", "token")

	const missingFolder = `{"status":404,"code":"FOLDER_NOT_FOUND"}`
	tests := []struct {
		name        string
		status      int
		body        string
		wantError   string
		wantMissing bool
	}{
		{"missing folder", http.StatusNotFound, missingFolder, "inbox folder not found", true},
		{"bare 404", http.StatusNotFound, "", "404 Not Found", false},
		{"other 404 code", http.StatusNotFound, `{"code":"FILE_NOT_FOUND"}`, "404 Not Found", false},
		{"malformed 404 body", http.StatusNotFound, `{"code":"FOLDER_NOT_FOUND"`, "404 Not Found", false},
		{"unauthorized", http.StatusUnauthorized, missingFolder, "401 Unauthorized", false},
		{"forbidden", http.StatusForbidden, missingFolder, "authentication error", false},
		{"upstream failure", http.StatusBadGateway, missingFolder, "502 Bad Gateway", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := mockClient{listResponse: &http.Response{
				StatusCode: tt.status,
				Status:     strconv.Itoa(tt.status) + " " + http.StatusText(tt.status),
				Body:       io.NopCloser(strings.NewReader(tt.body)),
			}}
			fileManager := defaultFileManager{client: client}
			fileList, err := fileManager.ListFiles(true, 0, 50000, false)
			_, missing := err.(*FolderNotFoundError)
			if fileList != nil || err == nil || err.Error() != tt.wantError || missing != tt.wantMissing {
				t.Fatalf("ListFiles() = (%v, %T: %v), want nil and %q (missing folder: %t)", fileList, err, err, tt.wantError, tt.wantMissing)
			}
		})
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
