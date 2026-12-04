package files

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/requests"
)

type mockClient struct {
}

func (mockClient) DoRequest(method, url string, _ io.Reader, _, params map[string]string, _, _ string) (*http.Response, error) {
	// LIST  ----------------------------------------------------------------
	if strings.HasSuffix(url, "/files") && method == http.MethodGet {
		if p := params["page"]; p == "0" {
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
	client := &paginationMockClient{}
	var requestClient requests.Client = client
	fileManager, err := NewFileManager(&requestClient)
	if err != nil {
		t.Error(err)
	}
	fileList, err := fileManager.ListFiles(false, 0, safePerPageLimit+100, false)

	if client.calls != 1 {
		t.Fatalf("request count: %d, expected 1", client.calls)
	}

	if client.params["inbox"] != "false" {
		t.Errorf("inbox: %q, expected false", client.params["inbox"])
	}

	if client.params["page"] != "0" {
		t.Errorf("page: %q, expected 0", client.params["page"])
	}

	expectedPerPage := strconv.Itoa(safePerPageLimit)
	if client.params["per_page"] != expectedPerPage {
		t.Errorf("per_page: %q, expected %s", client.params["per_page"], expectedPerPage)
	}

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
func TestListFilesOutboxFetchAllPages(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")

	client := &multiPageMockClient{}
	var requestClient requests.Client = client

	fileManager, err := NewFileManager(&requestClient)
	if err != nil {
		t.Fatal(err)
	}

	fileList, err := fileManager.ListFiles(false, 0, 2, true)
	if err != nil {
		t.Fatal(err)
	}

	if fileList == nil {
		t.Fatal("file list is nil")
	}

	if len(*fileList) != 3 {
		t.Fatalf("file count: %d, expected 3", len(*fileList))
	}

	if len(client.pages) != 3 {
		t.Fatalf("request count: %d, expected 3", len(client.pages))
	}

	if client.pages[0] != "0" || client.pages[1] != "1" || client.pages[2] != "2" {
		t.Errorf("requested pages: %v, expected [0 1 2]", client.pages)
	}
}

func TestListFilesOutboxPaginationContinuesAfterFirstPageOffset(t *testing.T) {
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")

	client := &offsetPaginationMockClient{}
	var requestClient requests.Client = client

	fileManager, err := NewFileManager(&requestClient)
	if err != nil {
		t.Fatal(err)
	}

	fileList, err := fileManager.ListFiles(false, 1, 750, false)
	if err != nil {
		t.Fatal(err)
	}

	if fileList == nil {
		t.Fatal("file list is nil")
	}

	if len(*fileList) != 750 {
		t.Fatalf("file count: %d, expected 750", len(*fileList))
	}

	if len(client.pages) != 2 || client.pages[0] != "1" || client.pages[1] != "2" {
		t.Fatalf("requested pages: %v, expected [1 2]", client.pages)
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
func TestListFilesOutboxServiceUnavailable(t *testing.T) {
	t.Setenv("CENTRAL_EGA_USERNAME", "user")
	t.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	t.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	t.Setenv("ELIXIR_AAI_TOKEN", "token")

	var client requests.Client = serviceUnavailableMockClient{}

	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Fatal(err)
	}

	fileList, err := fileManager.ListFiles(false, 0, 100, false)

	if err == nil {
		t.Fatal("expected an error for HTTP 503")
	}

	if fileList != nil {
		t.Errorf("file list: %v, expected nil", *fileList)
	}

	expected := "outbox listing failed: the TSD File API is unavailable or timed out; try again with a smaller --per-page value"

	if err.Error() != expected {
		t.Errorf("error: %q, expected %q", err.Error(), expected)
	}
}

type paginationMockClient struct {
	params map[string]string
	calls  int
}

func (c *paginationMockClient) DoRequest(
	method, url string,
	_ io.Reader,
	_, params map[string]string,
	_, _ string,
) (*http.Response, error) {
	c.calls++
	c.params = params

	body := io.NopCloser(strings.NewReader(
		`{"files":[{"fileName":"test2.enc","size":100,"modifiedDate":"2010"}]}`,
	))

	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       body,
	}, nil
}

type multiPageMockClient struct {
	pages []string
}

func (c *multiPageMockClient) DoRequest(
	method, url string,
	_ io.Reader,
	_, params map[string]string,
	_, _ string,
) (*http.Response, error) {
	c.pages = append(c.pages, params["page"])

	var responseBody string

	switch params["page"] {
	case "0":
		responseBody = `{
			"files": [
				{"fileName":"first.enc","size":100,"modifiedDate":"2010"},
				{"fileName":"second.enc","size":200,"modifiedDate":"2011"}
			]
		}`
	case "1":
		responseBody = `{
			"files": [
				{"fileName":"third.enc","size":300,"modifiedDate":"2012"}
			]
		}`
	case "2":
		responseBody = `{"files":[]}`
	default:
		responseBody = `{"files":[]}`
	}

	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(responseBody)),
	}, nil
}

type offsetPaginationMockClient struct {
	pages []string
}

func (c *offsetPaginationMockClient) DoRequest(
	method, url string,
	_ io.Reader,
	_, params map[string]string,
	_, _ string,
) (*http.Response, error) {
	c.pages = append(c.pages, params["page"])

	page := params["page"]
	perPage := params["per_page"]
	if perPage != strconv.Itoa(safePerPageLimit) {
		return &http.Response{
			StatusCode: http.StatusBadRequest,
			Body:       io.NopCloser(strings.NewReader("unexpected per_page")),
		}, nil
	}

	if page == "1" || page == "2" {
		files := make([]string, 0, safePerPageLimit)
		for i := 0; i < safePerPageLimit; i++ {
			files = append(files, fmt.Sprintf(`{"fileName":"f-%s-%d.enc","size":100,"modifiedDate":"2010"}`, page, i))
		}
		responseBody := `{"files":[` + strings.Join(files, ",") + `]}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(responseBody)),
		}, nil
	}

	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"files":[]}`)),
	}, nil
}

type serviceUnavailableMockClient struct{}

func (serviceUnavailableMockClient) DoRequest(
	_, _ string,
	_ io.Reader,
	_, _ map[string]string,
	_, _ string,
) (*http.Response, error) {
	return &http.Response{
		Status:     "503 Service Unavailable",
		StatusCode: http.StatusServiceUnavailable,
		Body:       io.NopCloser(strings.NewReader("")),
	}, nil
}
