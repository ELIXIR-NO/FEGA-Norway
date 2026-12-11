package streaming

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The tests in this file describe how a download should cope with outliving
// its token or its connection (#955). They fail until that is implemented.

// fakeProxy stands in for the FEGA proxy: it lists the outbox and serves the
// files in it, whole or from an offset. Like the real proxy it checks the token
// only when a request starts.
type fakeProxy struct {
	mu           sync.Mutex
	files        map[string][]byte
	tokenExpired bool
	cutNext      bool          // drop the connection halfway through the next file
	requests     []fileRequest // every file request, in order
}

type fileRequest struct {
	name       string
	rangeStart int // 0 when the whole file was asked for
}

func (p *fakeProxy) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

func (p *fakeProxy) requestsFor(name string) []fileRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	var matching []fileRequest
	for _, request := range p.requests {
		if request.name == name {
			matching = append(matching, request)
		}
	}
	return matching
}

func (p *fakeProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.tokenExpired {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/files" {
		var entries []string
		for name, content := range p.files {
			entries = append(entries, fmt.Sprintf(`{"fileName":%q,"size":%d}`, name, len(content)))
		}
		fmt.Fprintf(w, `{"files":[%s]}`, strings.Join(entries, ","))
		return
	}

	name := strings.TrimPrefix(r.URL.Path, "/stream/")
	content, ok := p.files[name]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	// Only the "bytes=<start>-" form is understood, which is all a resume needs.
	start, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-"))
	p.requests = append(p.requests, fileRequest{name: name, rangeStart: start})
	rest := content[start:]
	w.Header().Set("Content-Length", strconv.Itoa(len(rest)))
	if start > 0 {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(content)-1, len(content)))
		w.WriteHeader(http.StatusPartialContent)
	}
	if !p.cutNext {
		_, _ = w.Write(rest)
		return
	}
	p.cutNext = false
	_, _ = w.Write(rest[:len(rest)/2])
	w.(http.Flusher).Flush()
	panic(http.ErrAbortHandler) // closes the connection without finishing the body
}

// startFakeProxy points a new streamer at a fake proxy and moves the test into
// an empty directory, since downloads land in the working directory.
func startFakeProxy(t *testing.T, files map[string][]byte) (*fakeProxy, Streamer) {
	t.Helper()
	proxy := &fakeProxy{files: files}
	server := httptest.NewServer(proxy)
	t.Cleanup(server.Close)
	t.Setenv("LOCAL_EGA_INSTANCE_URL", server.URL)
	t.Chdir(t.TempDir())

	streamer, err := NewStreamer(nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return proxy, streamer
}

func assertDownloaded(t *testing.T, name string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil {
		t.Errorf("%s was not downloaded: %v", name, err)
		return
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s: got %d bytes that differ from the %d bytes in the outbox", name, len(got), len(want))
	}
}

// A whole-outbox download asks for one file after the other with the token it
// was started with, so a token that expires on the way stops it. Running the
// same download again with a new token should pick up where it stopped: skip
// what is already complete and fetch the rest.
func TestDownloadContinuesAfterTokenExpiry(t *testing.T) {
	outbox := map[string][]byte{
		"first.c4gh":  []byte("first file"),
		"second.c4gh": []byte("second file"),
	}
	proxy, streamer := startFakeProxy(t, outbox)

	if err := streamer.Download("first.c4gh", false); err != nil {
		t.Fatalf("first file with a valid token: %v", err)
	}
	proxy.set(func() { proxy.tokenExpired = true })
	if err := streamer.Download("second.c4gh", false); err == nil {
		t.Fatal("second file with an expired token: expected an error")
	}

	// The user gets a new token and runs the same download again.
	proxy.set(func() { proxy.tokenExpired = false })
	for _, name := range []string{"first.c4gh", "second.c4gh"} {
		if err := streamer.Download(name, false); err != nil {
			t.Errorf("rerun, %s: %v", name, err)
		}
	}

	for name, content := range outbox {
		assertDownloaded(t, name, content)
	}
	if n := len(proxy.requestsFor("first.c4gh")); n != 1 {
		t.Errorf("first.c4gh was already complete, but it was requested %d times", n)
	}
}

// A connection that drops in the middle of a file should not cost the part
// that already arrived: the next attempt asks only for the rest.
func TestDownloadResumesAfterConnectionDrop(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789abcdef"), 64*1024) // 1 MiB
	proxy, streamer := startFakeProxy(t, map[string][]byte{"large.c4gh": content})

	proxy.set(func() { proxy.cutNext = true })
	_ = streamer.Download("large.c4gh", false) // the connection drops halfway
	if err := streamer.Download("large.c4gh", false); err != nil {
		t.Errorf("second attempt: %v", err)
	}

	assertDownloaded(t, "large.c4gh", content)
	requests := proxy.requestsFor("large.c4gh")
	if len(requests) != 2 {
		t.Fatalf("expected 2 requests for the file, got %d", len(requests))
	}
	if requests[1].rangeStart == 0 {
		t.Error("second attempt asked for the whole file again instead of the missing part")
	}
}
