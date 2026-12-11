package files

import (
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/requests"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type mockClient struct {
	calls []map[string]string
}

func (m *mockClient) DoRequest(method, url string, _ io.Reader, _, params map[string]string, _, _ string) (*http.Response, error) {
	paramsCopy := map[string]string{}
	for k, v := range params {
		paramsCopy[k] = v
	}
	m.calls = append(m.calls, paramsCopy)

	// LIST  ----------------------------------------------------------------
	if strings.HasSuffix(url, "/files") && method == http.MethodGet {
		if p := params["page"]; p == "2" {
			body := io.NopCloser(strings.NewReader(`{"message":"page does not exist"}`))
			return &http.Response{StatusCode: http.StatusForbidden, Body: body}, nil
		}
		if p := params["page"]; p == "0" {
			var body io.ReadCloser
			if params["inbox"] == "" || params["inbox"] == "true" {
				body = io.NopCloser(strings.NewReader(`{"files":[{"fileName":"test.enc","size":100,"modifiedDate":"2010"}]}`))
			} else {
				body = io.NopCloser(strings.NewReader(`{"files":[{"fileName":"test2.enc","size":100,"modifiedDate":"2010"}]}`))
			}
			return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
		}
		if p := params["page"]; p == "1" {
			if params["per_page"] == "10000" {
				body := io.NopCloser(strings.NewReader(`{"files":[]}`))
				return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
			}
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
	mock := &mockClient{}
	var client requests.Client = mock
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
	if len(mock.calls) < 1 {
		t.Fatal("expected at least one API call")
	}
	if mock.calls[0]["page"] != "0" {
		t.Errorf("page in first call: %s (expected: 0)", mock.calls[0]["page"])
	}
	if mock.calls[0]["per_page"] != "10000" {
		t.Errorf("per_page in first call: %s (expected: 10000)", mock.calls[0]["per_page"])
	}

}

func TestListFilesOutbox(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")
	mock := &mockClient{}
	var client requests.Client = mock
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
	if len(mock.calls) != 1 {
		t.Fatalf("calls: %d (expected: 1)", len(mock.calls))
	}
	if mock.calls[0]["page"] != "1" {
		t.Errorf("page in first call: %s (expected: 1)", mock.calls[0]["page"])
	}
	if mock.calls[0]["per_page"] != "50000" {
		t.Errorf("per_page in first call: %s (expected: 50000)", mock.calls[0]["per_page"])
	}
}

func TestDeleteInboxFile200(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")
	var client requests.Client = &mockClient{}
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
	var client requests.Client = &mockClient{}
	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Error(err)
	}
	err = fileManager.DeleteFile("12")
	if err == nil {
		t.Error(err)
	}
}

func TestListFilesPageNotFound(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")
	var client requests.Client = &mockClient{}
	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Error(err)
	}
	fileList, err := fileManager.ListFiles(true, 2, 1000, false)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if fileList == nil {
		t.Fatal("expected non-nil file list")
	}
	if len(*fileList) != 0 {
		t.Fatalf("expected empty file list, got %d item(s)", len(*fileList))
	}
}
