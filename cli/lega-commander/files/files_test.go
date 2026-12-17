package files

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/requests"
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
	fileList, err := fileManager.ListFiles(true, 1, 10000, true)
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
	fileList, err := fileManager.ListFiles(false, 1, 10000, false)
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

// inboxLookupClient answers the inbox listing with body, and records the query of the last call.
type inboxLookupClient struct {
	status    int
	body      func(params map[string]string) string
	lastQuery *map[string]string
}

func (c inboxLookupClient) DoRequest(_, _ string, _ io.Reader, _, params map[string]string, _, _ string) (*http.Response, error) {
	*c.lastQuery = params
	return &http.Response{
		StatusCode: c.status,
		Status:     http.StatusText(c.status),
		Body:       io.NopCloser(strings.NewReader(c.body(params))),
	}, nil
}

func inboxHasFile(t *testing.T, status int, body func(params map[string]string) string, fileName string) (bool, map[string]string, error) {
	t.Helper()
	t.Setenv("CENTRAL_EGA_USERNAME", "user")
	t.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	t.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	t.Setenv("ELIXIR_AAI_TOKEN", "token")
	query := map[string]string{}
	var client requests.Client = inboxLookupClient{status: status, body: body, lastQuery: &query}
	fileManager, err := NewFileManager(&client)
	if err != nil {
		t.Fatal(err)
	}
	found, err := fileManager.InboxHasFile(fileName)
	return found, query, err
}

func answer(body string) func(map[string]string) string {
	return func(map[string]string) string { return body }
}

func TestInboxHasFileAsksTheProxyForThatOneFile(t *testing.T) {
	onlyThatFile := func(params map[string]string) string {
		if params["fileName"] == "a.c4gh" {
			return `{"files":[{"fileName":"a.c4gh","size":12}]}`
		}
		return `{"files":[]}`
	}
	found, query, err := inboxHasFile(t, http.StatusOK, onlyThatFile, "a.c4gh")
	if err != nil || !found {
		t.Fatalf("found: %v, error: %v (expected: true, nil)", found, err)
	}
	if query["inbox"] != "true" || query["fileName"] != "a.c4gh" {
		t.Errorf("query: %v (expected: inbox=true, fileName=a.c4gh)", query)
	}
}

func TestInboxHasFileWhenTheProxyAnswersNoFiles(t *testing.T) {
	found, _, err := inboxHasFile(t, http.StatusOK, answer(`{"files":[]}`), "a.c4gh")
	if err != nil || found {
		t.Errorf("found: %v, error: %v (expected: false, nil)", found, err)
	}
}

func TestInboxHasFileSearchesTheListingOfAnOlderProxy(t *testing.T) {
	wholeInbox := answer(`{"files":[{"fileName":"b.c4gh"},{"fileName":"a.c4gh"},{"fileName":"c.c4gh"}]}`)

	found, _, err := inboxHasFile(t, http.StatusOK, wholeInbox, "a.c4gh")
	if err != nil || !found {
		t.Errorf("found: %v, error: %v (expected: true, nil)", found, err)
	}

	found, _, err = inboxHasFile(t, http.StatusOK, wholeInbox, "d.c4gh")
	if err != nil || found {
		t.Errorf("found: %v, error: %v (expected: false, nil)", found, err)
	}
}

func TestInboxHasFileFailsOnANullListingFromAnOlderProxy(t *testing.T) {
	nullFiles := answer(`Cannot invoke "no.uio.ifi.tc.model.pojo.TSDFiles.setStatusCode(int)" because "tsdFiles" is null`)
	found, _, err := inboxHasFile(t, http.StatusForbidden, nullFiles, "a.c4gh")
	if err == nil || found {
		t.Errorf("found: %v, error: %v (expected: false, an error)", found, err)
	}
}

func TestInboxHasFileIsFalseForAFolderNotFoundProblem(t *testing.T) {
	problem := answer(`{"type":"about:blank","title":"Not Found","status":404,"code":"FOLDER_NOT_FOUND"}`)
	found, _, err := inboxHasFile(t, http.StatusNotFound, problem, "a.c4gh")
	if err != nil || found {
		t.Errorf("found: %v, error: %v (expected: false, nil)", found, err)
	}
}

func TestInboxHasFileReportsA404ThatIsNotAMissingFolder(t *testing.T) {
	for _, body := range []string{
		"",
		"<html>404 page not found</html>",
		`{"status":404,"code":"FILE_NOT_FOUND"}`,
	} {
		found, _, err := inboxHasFile(t, http.StatusNotFound, answer(body), "a.c4gh")
		if err == nil || found {
			t.Errorf("%q: found: %v, error: %v (expected: false, an error)", body, found, err)
		}
	}
}

func TestInboxHasFileReportsOtherFailures(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusInternalServerError, http.StatusBadGateway} {
		found, _, err := inboxHasFile(t, status, answer(""), "a.c4gh")
		if err == nil || found {
			t.Errorf("%d: found: %v, error: %v (expected: false, an error)", status, found, err)
		}
	}
}

func TestListPageContinuation(t *testing.T) {
	t.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	t.Setenv("ELIXIR_AAI_TOKEN", "token")
	for _, tc := range []struct {
		name string
		body string
		more bool
	}{
		{"short page", `{"files":[{"fileName":"a"}],"page":"/files?page=1"}`, true},
		{"empty page", `{"files":[],"page":"/files?page=1"}`, true},
		{"full last page", `{"files":[{"fileName":"a"},{"fileName":"b"}],"page":null}`, false},
		{"legacy array", `[{"fileName":"a"},{"fileName":"b"}]`, true},
		{"legacy short page", `{"files":[{"fileName":"a"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var client requests.Client = staticClient{status: http.StatusOK, body: tc.body}
			fm, err := NewFileManager(&client)
			if err != nil {
				t.Fatal(err)
			}
			listing, err := fm.ListPage(false, 0, 2)
			if err != nil {
				t.Fatal(err)
			}
			if listing.HasNext != tc.more {
				t.Errorf("HasNext = %v, want %v", listing.HasNext, tc.more)
			}
		})
	}
}
