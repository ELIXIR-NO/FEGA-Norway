// Package requests contains structure an helper methods for performing HTTP requests towards LocalEGA instance.
package requests

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/conf"
	"github.com/golang-jwt/jwt"
)

const proxyAuthorization = "Proxy-Authorization"

// renewalMargin is how long before its expiry the LS AAI token is renewed.
const renewalMargin = time.Hour

// Client is an interface providing DoRequest method for performing HTTP requests towards LocalEGA instance.
type Client interface {
	DoRequest(method string, url string, body io.Reader, headers map[string]string, params map[string]string, username string, password string) (*http.Response, error)
}

type defaultClient struct {
	client http.Client
}

// NewClient constructs Client instance, possibly accepting custom http.Client implementation.
func NewClient(client *http.Client) Client {
	defaultClient := defaultClient{}
	if client != nil {
		defaultClient.client = *client
	} else if conf.NewConfiguration().GetTLSSkipVerify() {
		log.Println("WARNING: LEGA_COMMANDER_TLS_SKIP_VERIFY is enabled – TLS certificate verification is disabled for uploads. This should only be used for testing with trusted servers.")
		defaultClient.client = http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // #nosec G402
			},
		}
	} else {
		defaultClient.client = *http.DefaultClient
	}
	return defaultClient
}

// DoRequest method can perform different HTTP requests with different parameters towards LocalEGA instance.
// If a refresh token is configured, the LS AAI token is renewed an hour before it expires. Should the proxy
// refuse a token that did not look expired, the token is renewed then and the request is sent once more.
func (c defaultClient) DoRequest(method, url string, body io.Reader, headers, params map[string]string, username, password string) (*http.Response, error) {
	configuration := conf.NewConfiguration()
	token := strings.TrimPrefix(headers[proxyAuthorization], "Bearer ")
	if token == "" || configuration.GetElixirAAIRefreshToken() == "" {
		return c.send(method, url, body, headers, params, username, password)
	}
	expiring := expiresSoon(token)
	if expiring {
		// If this fails the request is sent anyway, the old token may still be valid for a moment.
		headers, _ = c.withRenewedToken(configuration, headers)
	}
	response, err := c.send(method, url, body, headers, params, username, password)
	if err != nil || expiring || !tokenRefused(response) || !rewind(body) {
		return response, err
	}
	headers, renewed := c.withRenewedToken(configuration, headers)
	if !renewed {
		return response, nil
	}
	_ = response.Body.Close()
	return c.send(method, url, body, headers, params, username, password)
}

// withRenewedToken returns the headers with a new LS AAI token, or as they are if the renewal failed.
func (c defaultClient) withRenewedToken(configuration conf.Configuration, headers map[string]string) (map[string]string, bool) {
	token, err := c.renewToken(configuration)
	if err != nil {
		log.Println("Could not renew the LS AAI token: " + err.Error())
		return headers, false
	}
	log.Println("The LS AAI token has been renewed.")
	headers = maps.Clone(headers)
	headers[proxyAuthorization] = "Bearer " + token
	return headers, true
}

// tokenRefused tells whether the proxy refused the request because of its LS AAI token.
func tokenRefused(response *http.Response) bool {
	return response.StatusCode == http.StatusUnauthorized &&
		strings.Contains(response.Header.Get("WWW-Authenticate"), "invalid_token")
}

// rewind moves a body that has been sent back to its start, so that it can be sent again.
func rewind(body io.Reader) bool {
	if body == nil {
		return true
	}
	seeker, ok := body.(io.Seeker)
	if !ok {
		return false
	}
	_, err := seeker.Seek(0, io.SeekStart)
	return err == nil
}

// expiresSoon tells whether the token has expired or will within renewalMargin.
// The signature is not checked, that is up to the proxy.
func expiresSoon(token string) bool {
	claims := jwt.MapClaims{}
	if _, _, err := new(jwt.Parser).ParseUnverified(token, claims); err != nil {
		return false
	}
	return !claims.VerifyExpiresAt(time.Now().Add(renewalMargin).Unix(), false)
}

// renewToken exchanges the refresh token for a new LS AAI token at the proxy and stores both.
func (c defaultClient) renewToken(configuration conf.Configuration) (string, error) {
	payload, err := json.Marshal(map[string]string{"refreshToken": configuration.GetElixirAAIRefreshToken()})
	if err != nil {
		return "", err
	}
	response, err := c.send(
		http.MethodPost,
		configuration.GetLocalEGAInstanceURL()+"/token/refresh",
		bytes.NewReader(payload),
		map[string]string{"Content-Type": "application/json"},
		nil,
		"",
		"",
	)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		// The proxy says in the detail what to do about it, such as logging in again.
		var problem struct {
			Detail string `json:"detail"`
		}
		if json.NewDecoder(response.Body).Decode(&problem) == nil && problem.Detail != "" {
			return "", errors.New(response.Status + ": " + problem.Detail)
		}
		return "", errors.New(response.Status)
	}
	var tokens struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	if err := json.NewDecoder(response.Body).Decode(&tokens); err != nil {
		return "", err
	}
	if tokens.AccessToken == "" {
		return "", errors.New("the proxy returned no access token")
	}
	configuration.SetElixirAAITokens(tokens.AccessToken, tokens.RefreshToken)
	return tokens.AccessToken, nil
}

func (c defaultClient) send(method, url string, body io.Reader, headers, params map[string]string, username, password string) (*http.Response, error) {
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	for name, header := range headers {
		request.Header.Add(name, header)
	}
	if params != nil {
		query := request.URL.Query()
		for name, param := range params {
			query.Add(name, param)
		}
		request.URL.RawQuery = query.Encode()
	}

	if username != "" && password != "" {
		request.SetBasicAuth(username, password)
	}

	return c.client.Do(request)
}
