package streaming

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/conf"
	"github.com/golang-jwt/jwt"
)

// The tests in this file describe how a download should cope with outliving
// its token or its connection (#955). Renewing the token is implemented; the
// tests for skipping complete files and for resuming fail until that is too.

// fakeProxy stands in for the FEGA proxy: it lists the outbox and serves the
// files in it, whole or from an offset. Like the real proxy it checks the token
// only when a request starts, and exchanges a refresh token for a new token.
type fakeProxy struct {
	mu           sync.Mutex
	files        map[string][]byte
	tokenExpired bool
	refreshToken string        // the refresh token that is exchanged for a new token, if any
	renewedToken string        // the new token handed out for it
	refreshes    int           // how often a refresh token was exchanged
	cutNext      bool          // drop the connection halfway through the next file
	requests     []fileRequest // every file request, in order
}

type fileRequest struct {
	name       string
	rangeStart int    // 0 when the whole file was asked for
	token      string // the LS AAI token the request came with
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

	if r.URL.Path == "/token/refresh" {
		var request map[string]string
		_ = json.NewDecoder(r.Body).Decode(&request)
		if p.refreshToken == "" || request["refreshToken"] != p.refreshToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p.tokenExpired = false
		p.refreshes++
		fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":"next"}`, p.renewedToken)
		return
	}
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
	token := strings.TrimPrefix(r.Header.Get("Proxy-Authorization"), "Bearer ")
	p.requests = append(p.requests, fileRequest{name: name, rangeStart: start, token: token})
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
	proxy := &fakeProxy{files: files, renewedToken: "renewed"}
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

func tokenExpiringIn(t *testing.T, validity time.Duration) string {
	t.Helper()
	claims := jwt.MapClaims{"exp": time.Now().Add(validity).Unix()}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	return token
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

// With a refresh token configured, a token that runs out on the way does not
// stop the download: it is renewed through the proxy before the next request.
func TestDownloadRenewsTokenBeforeExpiry(t *testing.T) {
	first, second := []byte("first file"), []byte("second file")
	proxy, streamer := startFakeProxy(t, map[string][]byte{"first.c4gh": first, "second.c4gh": second})
	proxy.set(func() { proxy.refreshToken = "refresh" })
	t.Setenv("ELIXIR_AAI_TOKEN", tokenExpiringIn(t, 3*time.Hour))
	t.Setenv("ELIXIR_AAI_REFRESH_TOKEN", "refresh")

	if err := streamer.Download("first.c4gh", false); err != nil {
		t.Fatalf("first.c4gh: %v", err)
	}
	if proxy.refreshes != 0 {
		t.Fatal("the token was renewed hours before it expires")
	}
	// Time passes: the token is about to expire, and the proxy would refuse it.
	t.Setenv("ELIXIR_AAI_TOKEN", tokenExpiringIn(t, time.Minute))
	proxy.set(func() { proxy.tokenExpired = true })
	if err := streamer.Download("second.c4gh", false); err != nil {
		t.Fatalf("second.c4gh, with the token about to expire: %v", err)
	}

	assertDownloaded(t, "first.c4gh", first)
	assertDownloaded(t, "second.c4gh", second)
	if token := os.Getenv("ELIXIR_AAI_TOKEN"); token != "renewed" {
		t.Errorf("token after the download is %q, want the renewed one", token)
	}
}

// Researchers often run lega-commander in a shell loop, one call per file. Every
// call starts with the tokens the shell has, so what one call renewed has to
// reach the next one: through the token file in the working directory.
func TestNextRunContinuesWithRenewedTokens(t *testing.T) {
	proxy, streamer := startFakeProxy(t, map[string][]byte{
		"first.c4gh":  []byte("first file"),
		"second.c4gh": []byte("second file"),
	})
	fromLogin, renewed := tokenExpiringIn(t, time.Minute), tokenExpiringIn(t, 24*time.Hour)
	proxy.set(func() { proxy.refreshToken, proxy.renewedToken = "refresh", renewed })

	for _, name := range []string{"first.c4gh", "second.c4gh"} {
		// A new run: the shell still has the tokens from the login.
		t.Setenv("ELIXIR_AAI_TOKEN", fromLogin)
		t.Setenv("ELIXIR_AAI_REFRESH_TOKEN", "refresh")
		if err := streamer.Download(name, false); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	if proxy.refreshes != 1 {
		t.Errorf("the token was renewed %d times, want once: the second run has the token file", proxy.refreshes)
	}
	for _, name := range []string{"first.c4gh", "second.c4gh"} {
		if requests := proxy.requestsFor(name); len(requests) != 1 || requests[0].token != renewed {
			t.Errorf("%s was not asked for once with the renewed token", name)
		}
	}
}

// After a new login the token file of the earlier one is out of date. It must
// not get in the way of the tokens the user has just set.
func TestNewLoginOverridesAnOutdatedTokenFile(t *testing.T) {
	content := []byte("the file")
	proxy, streamer := startFakeProxy(t, map[string][]byte{"file.c4gh": content})
	outdated := fmt.Sprintf(`{"accessToken":%q,"refreshToken":"outdated"}`, tokenExpiringIn(t, -time.Hour))
	if err := os.WriteFile(conf.TokenFile, []byte(outdated), 0600); err != nil {
		t.Fatal(err)
	}
	fromNewLogin := tokenExpiringIn(t, 24*time.Hour)
	t.Setenv("ELIXIR_AAI_TOKEN", fromNewLogin)
	t.Setenv("ELIXIR_AAI_REFRESH_TOKEN", "refresh")

	if err := streamer.Download("file.c4gh", false); err != nil {
		t.Fatal(err)
	}

	assertDownloaded(t, "file.c4gh", content)
	if requests := proxy.requestsFor("file.c4gh"); len(requests) != 1 || requests[0].token != fromNewLogin {
		t.Error("the file was not asked for with the token from the new login")
	}
	if proxy.refreshes != 0 {
		t.Errorf("the token was renewed %d times, though the new one is valid for a day", proxy.refreshes)
	}
}
