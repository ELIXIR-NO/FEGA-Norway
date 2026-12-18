package requests

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/conf"
	"github.com/golang-jwt/jwt"
	"github.com/logrusorgru/aurora/v4"
)

var server *httptest.Server
var client Client
var url string

func TestMain(m *testing.M) {
	setup()
	code := m.Run()
	teardown()
	os.Exit(code)
}

func setup() {
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := make(map[string]string)
		auth, password, _ := r.BasicAuth()
		response["auth"] = auth
		response["pass"] = password
		response["header"] = r.Header.Get("header")
		response["params"] = r.URL.RawQuery
		bytes, err := json.Marshal(response)
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		_, err = w.Write(bytes)
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
	}))
	client = NewClient(server.Client())
	url = server.URL
}

func TestDoRequest(t *testing.T) {
	username := "username"
	password := "password"
	get, err := client.DoRequest(http.MethodGet,
		url,
		strings.NewReader("Body"),
		map[string]string{"header": "test header value"},
		map[string]string{"param": "test param value"},
		username,
		password)
	if err != nil {
		t.Error(err)
	}
	body := get.Body
	defer body.Close()
	bytes, err := io.ReadAll(body)
	if err != nil {
		t.Error(err)
	}
	response := string(bytes)
	if response != `{"auth":"username","header":"test header value","params":"param=test+param+value","pass":"password"}` {
		t.Error()
	}
}

func teardown() {
	server.Close()
}

// renewingProxy stands in for the FEGA proxy: it hands out the token "access-2"
// in exchange for the refresh token "refresh-1" and records what it is sent.
type renewingProxy struct {
	refreshes     int
	authorization string // Proxy-Authorization header of the last request
	challenge     string // if set, any token but "access-2" is refused with this challenge
}

func (p *renewingProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token/refresh" {
		p.refreshes++
		var request map[string]string
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request["refreshToken"] != "refresh-1" {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"REFRESH_TOKEN_INVALID","detail":"log in again"}`))
			return
		}
		_, _ = w.Write([]byte(`{"accessToken":"access-2","refreshToken":"refresh-2"}`))
		return
	}
	p.authorization = r.Header.Get("Proxy-Authorization")
	if p.challenge != "" && p.authorization != "Bearer access-2" {
		w.Header().Set("WWW-Authenticate", p.challenge)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_, _ = io.Copy(w, r.Body)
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

func TestDoRequestRenewsTokenBeforeExpiry(t *testing.T) {
	tests := []struct {
		name         string
		token        string
		refreshToken string
		refreshes    int
		renewed      bool
	}{
		{"about to expire", tokenExpiringIn(t, time.Minute), "refresh-1", 1, true},
		{"expires within the hour", tokenExpiringIn(t, 59*time.Minute), "refresh-1", 1, true},
		{"already expired", tokenExpiringIn(t, -time.Minute), "refresh-1", 1, true},
		{"still valid", tokenExpiringIn(t, 61*time.Minute), "refresh-1", 0, false},
		{"no refresh token", tokenExpiringIn(t, time.Minute), "", 0, false},
		{"refresh token refused", tokenExpiringIn(t, time.Minute), "expired", 1, false},
		{"not a JWT", "opaque", "refresh-1", 0, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			proxy := &renewingProxy{}
			server := httptest.NewServer(proxy)
			defer server.Close()
			t.Chdir(t.TempDir())
			t.Setenv("LOCAL_EGA_INSTANCE_URL", server.URL)
			t.Setenv("ELIXIR_AAI_TOKEN", test.token)
			t.Setenv("ELIXIR_AAI_REFRESH_TOKEN", test.refreshToken)

			response, err := NewClient(nil).DoRequest(http.MethodGet, server.URL+"/files", nil,
				map[string]string{"Proxy-Authorization": "Bearer " + test.token}, nil, "", "")
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()

			wantToken, wantRefreshToken := test.token, test.refreshToken
			if test.renewed {
				wantToken, wantRefreshToken = "access-2", "refresh-2"
			}
			if proxy.refreshes != test.refreshes {
				t.Errorf("asked for a new token %d times, want %d", proxy.refreshes, test.refreshes)
			}
			if proxy.authorization != "Bearer "+wantToken {
				t.Errorf("request was sent with %q, want token %q", proxy.authorization, wantToken)
			}
			if os.Getenv("ELIXIR_AAI_TOKEN") != wantToken || os.Getenv("ELIXIR_AAI_REFRESH_TOKEN") != wantRefreshToken {
				t.Error("the tokens kept for the following requests are not the expected ones")
			}
			// Renewed tokens are also written down for the next run; nothing else touches the file.
			saved, err := os.ReadFile(conf.TokenFile)
			if test.renewed && string(saved) != `{"accessToken":"access-2","refreshToken":"refresh-2"}` {
				t.Errorf("token file holds %q (%v), want the renewed tokens", saved, err)
			}
			if !test.renewed && !os.IsNotExist(err) {
				t.Errorf("token file was written without a renewal: %q", saved)
			}
		})
	}
}

// A refresh token does not last forever. When the proxy refuses it, the user has to learn why
// the transfer is about to stop, and the proxy's answer says what to do.
func TestFailedRenewalTellsWhatTheProxyAnswered(t *testing.T) {
	proxy := &renewingProxy{}
	server := httptest.NewServer(proxy)
	defer server.Close()
	t.Chdir(t.TempDir())
	token := tokenExpiringIn(t, time.Minute)
	t.Setenv("LOCAL_EGA_INSTANCE_URL", server.URL)
	t.Setenv("ELIXIR_AAI_TOKEN", token)
	t.Setenv("ELIXIR_AAI_REFRESH_TOKEN", "expired")
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	response, err := NewClient(nil).DoRequest(http.MethodGet, server.URL+"/files", nil,
		map[string]string{"Proxy-Authorization": "Bearer " + token}, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if !strings.Contains(logged.String(), "401 Unauthorized: log in again") {
		t.Errorf("logged %q, want the status and the detail of the proxy's answer", logged.String())
	}
}

// The proxy can find a token invalid that did not look expired from here, for
// example when the clocks differ. That is the cue to renew it after all.
func TestDoRequestRenewsTokenTheProxyRefuses(t *testing.T) {
	const invalidToken = `Bearer error="invalid_token"`
	tests := []struct {
		name         string
		challenge    string
		refreshToken string
		refreshes    int
		status       int
	}{
		{"token refused", invalidToken, "refresh-1", 1, http.StatusOK},
		{"no refresh token", invalidToken, "", 0, http.StatusUnauthorized},
		{"refresh token refused", invalidToken, "expired", 1, http.StatusUnauthorized},
		{"refused for another reason", `Basic realm="EGA"`, "refresh-1", 0, http.StatusUnauthorized},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			proxy := &renewingProxy{challenge: test.challenge}
			server := httptest.NewServer(proxy)
			defer server.Close()
			token := tokenExpiringIn(t, 2*time.Hour)
			t.Chdir(t.TempDir())
			t.Setenv("LOCAL_EGA_INSTANCE_URL", server.URL)
			t.Setenv("ELIXIR_AAI_TOKEN", token)
			t.Setenv("ELIXIR_AAI_REFRESH_TOKEN", test.refreshToken)

			response, err := NewClient(nil).DoRequest(http.MethodPatch, server.URL+"/stream/file.c4gh",
				strings.NewReader("chunk"), map[string]string{"Proxy-Authorization": "Bearer " + token}, nil, "", "")
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)

			if response.StatusCode != test.status || proxy.refreshes != test.refreshes {
				t.Errorf("got %d after %d renewals, want %d after %d",
					response.StatusCode, proxy.refreshes, test.status, test.refreshes)
			}
			if test.status == http.StatusOK && string(body) != "chunk" {
				t.Errorf("the body was sent again as %q, want it whole", body)
			}
		})
	}
}
