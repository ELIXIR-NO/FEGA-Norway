package streaming

import (
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/files"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/requests"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/resuming"
	"github.com/chzyer/test"
	"github.com/logrusorgru/aurora/v4"
)

var uploader Streamer
var directUploader Streamer
var dir string
var file *os.File
var existingFile *os.File

func TestMain(m *testing.M) {
	setup()
	code := m.Run()
	teardown()
	os.Exit(code)
}

func setup() {
	var err error
	_ = os.Setenv("CENTRAL_EGA_USERNAME", "user")
	_ = os.Setenv("CENTRAL_EGA_PASSWORD", "pass")
	_ = os.Setenv("LOCAL_EGA_INSTANCE_URL", "http://localhost/")
	_ = os.Setenv("ELIXIR_AAI_TOKEN", "token")
	var client requests.Client = mockClient{}
	filesManager, err := files.NewFileManager(&client)
	if err != nil {
		log.Fatal(aurora.Red(err))
	}
	resumablesManager, err := resuming.NewResumablesManager(&client)
	if err != nil {
		log.Fatal(aurora.Red(err))
	}
	uploader, err = NewStreamer(&client, filesManager, resumablesManager, false)
	if err != nil {
		log.Fatal(aurora.Red(err))
	}
	_ = os.Setenv("TSD_PROXY_URL", "http://localhost")
	_ = os.Setenv("TSD_PROJ_NAME", "p2184")
	directUploader, err = NewStreamer(&client, filesManager, resumablesManager, true)
	if err != nil {
		log.Fatal(aurora.Red(err))
	}
	dir = "../test/files"
	file, err = os.Open("../test/files/sample.txt.enc")
	if err != nil {
		log.Fatal(aurora.Red(err))
	}
	existingFile, err = os.Open("../test/test.enc")
	if err != nil {
		log.Fatal(aurora.Red(err))
	}
}

type mockClient struct {
}

func (mockClient) DoRequest(
	method, url string,
	_ io.Reader,
	headers, params map[string]string,
	_, _ string,
) (*http.Response, error) {
	const mockJWT = "eyJhbGciOiJub25lIn0.eyJ1c2VyIjoidGVzdHVzZXIifQ."
	// TSD token exchange (used by -b mode, no Proxy-Authorization header)
	if strings.Contains(url, "/auth/lifesc/token") && method == http.MethodPost {
		body := io.NopCloser(strings.NewReader(`{"token":"` + mockJWT + `"}`))
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	}

	// TSD direct file upload (used by -b mode, uses Authorization not Proxy-Authorization)
	if strings.Contains(url, "/files/") && method == http.MethodPatch {
		body := io.NopCloser(strings.NewReader(`{"id":"mock-upload-id"}`))
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	}

	if method == http.MethodGet && headers["Authorization"] == "Bearer "+mockJWT {
		switch url {
		case "http://localhost/v1/p2184/egaout/testuser/files/direct%20file.enc":
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("from TSD"))}, nil
		case "http://localhost/v1/p2184/egaout/testuser/files/test2.enc":
			return &http.Response{StatusCode: http.StatusForbidden, Status: "403 Forbidden", Body: http.NoBody}, nil
		}
	}

	//auth check
	if !strings.HasPrefix(headers["Proxy-Authorization"], "Bearer ") {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}

	// notify endpoint for direct upload completion
	if strings.Contains(url, "/notify") && method == http.MethodPost {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}

	// list files (inbox / outbox)
	if strings.HasSuffix(url, "/files") {
		page := params["page"]
		if page != "" && page != "0" {
			empty := io.NopCloser(strings.NewReader(`{"files":[]}`))
			return &http.Response{StatusCode: http.StatusOK, Body: empty}, nil
		}
		var body io.ReadCloser
		if params["inbox"] == "" || params["inbox"] == "true" {
			body = io.NopCloser(
				strings.NewReader(`{"files":[{"fileName":"test.enc","size":100,"modifiedDate":"2010"}]}`),
			)
		} else {
			body = io.NopCloser(
				strings.NewReader(`{"files":[{"fileName":"test2.enc","size":100,"modifiedDate":"2010"},{"fileName":"direct file.enc","size":8}]}`),
			)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	}

	// resumable / streaming endpoints (mock PATCH/GET)
	if strings.Contains(url, "/stream/") {
		if method == http.MethodGet {
			// Simulate a file download
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("test")),
			}, nil
		}
		if method == http.MethodPatch {
			body := io.NopCloser(strings.NewReader(`{"id":"mock-upload-id"}`))
			return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
		}
	}

	return nil, nil
}

func TestUploadedFileExists(t *testing.T) {
	err := uploader.Upload(existingFile.Name(), false, false, false)
	if err == nil {
		t.Error()
	}
}

func TestUploadFile(t *testing.T) {
	err := uploader.Upload(file.Name(), false, false, false)
	if err != nil {
		t.Error(err)
	}
}

func TestUploadFolder(t *testing.T) {
	err := uploader.Upload(dir, false, false, false)
	if err == nil || !strings.HasSuffix(err.Error(), "not a Crypt4GH file") {
		t.Error(err)
	}
}

func TestDownloadFileRemoteDoesntExist(t *testing.T) {
	err := uploader.Download("notfoundfile.enc", false)
	if err == nil || !strings.HasSuffix(err.Error(), "not found in the outbox.") {
		t.Error(err)
	}
}

func TestDownloadFileRemoteExists(t *testing.T) {
	os.Remove("test2.enc")
	err := uploader.Download("test2.enc", false)
	if err != nil {
		t.Error(err)
	}
	file, err := os.Open("test2.enc")
	if err != nil {
		t.Error(err)
	}
	test.ReadString(file, "test")
	err = file.Close()
	if err != nil {
		t.Error(err)
	}
	err = os.Remove("test2.enc")
	if err != nil {
		t.Error(err)
	}
}

func TestDownloadFileLocalExists(t *testing.T) {
	_, err := os.Create("test2.enc")
	if err != nil {
		t.Error(err)
	}
	err = uploader.Download("test2.enc", false)
	if err == nil || !strings.HasSuffix(err.Error(), "exists locally, aborting.") {
		t.Error(err)
	}
	err = os.Remove("test2.enc")
	if err != nil {
		t.Error(err)
	}
}

// listingCountingClient answers as mockClient does and counts outbox listing requests.
type listingCountingClient struct {
	mockClient
	listCalls int
}

func (c *listingCountingClient) DoRequest(
	method, url string,
	body io.Reader,
	headers, params map[string]string,
	username, password string,
) (*http.Response, error) {
	if strings.HasSuffix(url, "/files") && method == http.MethodGet {
		c.listCalls++
	}
	return c.mockClient.DoRequest(method, url, body, headers, params, username, password)
}

func streamerWithCountingClient(t *testing.T) (Streamer, *listingCountingClient) {
	t.Helper()
	counting := &listingCountingClient{}
	var client requests.Client = counting
	streamer, err := NewStreamer(&client, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return streamer, counting
}

func TestDownloadAllReusesTheListing(t *testing.T) {
	t.Chdir(t.TempDir())
	streamer, counting := streamerWithCountingClient(t)

	listing := &[]files.File{
		{FileName: "test2.enc", Size: 100},
		{FileName: "direct file.enc", Size: 8},
	}
	if err := streamer.DownloadFiles(listing, false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"test2.enc", "direct file.enc"} {
		got, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "test" {
			t.Errorf("%s: unexpected download contents %q", name, got)
		}
	}
	if counting.listCalls != 0 {
		t.Errorf("outbox listing requested %d times during DownloadFiles (expected: 0)", counting.listCalls)
	}
}

func TestDownloadAllStopsWhenAFileExistsLocally(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("test2.enc", []byte("old"), 0666); err != nil {
		t.Fatal(err)
	}
	streamer, _ := streamerWithCountingClient(t)

	listing := &[]files.File{
		{FileName: "test2.enc", Size: 100},
		{FileName: "direct file.enc", Size: 8},
	}
	err := streamer.DownloadFiles(listing, false)
	if err == nil || !strings.Contains(err.Error(), "exists locally, aborting.") {
		t.Fatalf("error: %v (expected: aborts on an existing local file)", err)
	}
	if _, statErr := os.Stat("direct file.enc"); !os.IsNotExist(statErr) {
		t.Error("the remaining files must not download after a failure")
	}
}

func TestDirectDownloadFile(t *testing.T) {
	t.Chdir(t.TempDir())
	const name = "direct file.enc"
	if err := directUploader.Download("test2.enc", true); err == nil || err.Error() != "403 Forbidden" {
		t.Fatalf("expected 403 Forbidden, got %v", err)
	}

	if err := directUploader.Download(name, true); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "from TSD" {
		t.Errorf("unexpected download contents %q", got)
	}
}

func TestDirectUploadFile(t *testing.T) {
	err := directUploader.Upload(file.Name(), false, true, false)
	if err != nil {
		t.Error(err)
	}
}

// listingClient answers the inbox listing with status and body, and everything else as mockClient
// does.
type listingClient struct {
	mockClient
	status int
	body   string
}

func (c listingClient) DoRequest(method, url string, body io.Reader, headers, params map[string]string, username, password string) (*http.Response, error) {
	if strings.HasSuffix(url, "/files") && method == http.MethodGet {
		return &http.Response{
			StatusCode: c.status,
			Body:       io.NopCloser(strings.NewReader(c.body)),
		}, nil
	}
	return c.mockClient.DoRequest(method, url, body, headers, params, username, password)
}

func streamerWithListing(t *testing.T, status int, body string, direct bool) Streamer {
	t.Helper()
	var client requests.Client = listingClient{status: status, body: body}
	fileManager, err := files.NewFileManager(&client)
	if err != nil {
		t.Fatal(err)
	}
	resumablesManager, err := resuming.NewResumablesManager(&client)
	if err != nil {
		t.Fatal(err)
	}
	streamer, err := NewStreamer(&client, fileManager, resumablesManager, direct)
	if err != nil {
		t.Fatal(err)
	}
	return streamer
}

func TestFirstUploadWithoutAnInboxFolder(t *testing.T) {
	folderNotFound := `{"type":"about:blank","title":"Not Found","status":404,"code":"FOLDER_NOT_FOUND"}`
	for _, direct := range []bool{false, true} {
		streamer := streamerWithListing(t, http.StatusNotFound, folderNotFound, direct)
		if err := streamer.Upload(file.Name(), false, direct, false); err != nil {
			t.Errorf("direct=%v: %v", direct, err)
		}
	}
}

// An older proxy sends this 403 for a TSD outage as well as for a missing folder, and a direct upload
// past a check TSD could not answer may overwrite a file already in the inbox.
func TestDirectUploadStopsOnANullListingFromAnOlderProxy(t *testing.T) {
	streamer := streamerWithListing(t, http.StatusForbidden, `"tsdFiles" is null`, true)
	if err := streamer.Upload(file.Name(), false, true, false); err == nil {
		t.Error("error: nil (expected: the direct upload stops)")
	}
}

// inboxStub answers the duplicate check with inInbox and err.
type inboxStub struct {
	files.FileManager
	inInbox bool
	err     error
}

func (s inboxStub) InboxHasFile(string) (bool, error) {
	return s.inInbox, s.err
}

func streamerWithInbox(t *testing.T, inbox inboxStub, direct bool) Streamer {
	t.Helper()
	var client requests.Client = mockClient{}
	resumablesManager, err := resuming.NewResumablesManager(&client)
	if err != nil {
		t.Fatal(err)
	}
	streamer, err := NewStreamer(&client, inbox, resumablesManager, direct)
	if err != nil {
		t.Fatal(err)
	}
	return streamer
}

func TestUploadRefusesAFileAlreadyInTheInbox(t *testing.T) {
	err := streamerWithInbox(t, inboxStub{inInbox: true}, false).Upload(file.Name(), false, false, false)
	if err == nil || !strings.Contains(err.Error(), "is already in the inbox") {
		t.Errorf("error: %v (expected: already in the inbox)", err)
	}

	err = streamerWithInbox(t, inboxStub{inInbox: true}, true).Upload(file.Name(), false, true, false)
	if err == nil || !strings.Contains(err.Error(), "is already uploaded") {
		t.Errorf("direct error: %v (expected: already uploaded)", err)
	}
}

func TestUploadWhenTheDuplicateCheckFails(t *testing.T) {
	failing := inboxStub{err: errors.New("502 Bad Gateway")}

	if err := streamerWithInbox(t, failing, false).Upload(file.Name(), false, false, false); err != nil {
		t.Errorf("error: %v (expected: proxy mode uploads without the check)", err)
	}

	err := streamerWithInbox(t, failing, true).Upload(file.Name(), false, true, false)
	if err == nil || err.Error() != "502 Bad Gateway" {
		t.Errorf("direct error: %v (expected: direct mode stops on the check's failure)", err)
	}
}

func teardown() {
	_ = os.Unsetenv("CENTRAL_EGA_USERNAME")
	_ = os.Unsetenv("CENTRAL_EGA_PASSWORD")
	_ = os.Unsetenv("LOCAL_EGA_INSTANCE_URL")
	_ = os.Unsetenv("ELIXIR_AAI_TOKEN")
	_ = os.Unsetenv("TSD_PROXY_URL")
	_ = os.Unsetenv("TSD_PROJ_NAME")
}
