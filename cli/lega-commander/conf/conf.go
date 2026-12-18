// Package conf contains structure and methods to create/load configuration for the application.
package conf

import (
	"encoding/json"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/golang-jwt/jwt"
	"github.com/logrusorgru/aurora/v4"
)

const defaultInstanceURL = "https://ega.elixir.no"
const defaultTSDFileAPIVersion = "v1"
const defaultTSDService = "ega"
const defaultTSDProject = "p969"
const defaultTSDfileAPIproxyURL = "https://ega.elixir.no"
const defaultChunkSize = 50

// TokenFile is where the LS AAI tokens are kept after a renewal. It lies in the working directory,
// so that the next run started there carries on with them instead of the older ones in the environment.
const TokenFile = ".lega-commander-tokens.json"

type tokens struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
}

var once sync.Once
var instance *defaultConfiguration

// Configuration interface is a holder for application settings.
type Configuration interface {
	ConcatenateURLPartsToString(array []string) string
	GetTSDproxyURL() string
	GetTSDAPIVersion() string
	GetTSDProjectName() string
	GetTSDservice() string
	GetTSDOutboxURL() string
	GetTSDURL() string
	GetCentralEGAUsername() string
	GetCentralEGAPassword() string
	GetLocalEGAInstanceURL() string
	GetElixirAAIToken() string
	GetElixirAAIRefreshToken() string
	SetElixirAAITokens(accessToken, refreshToken string)
	GetChunkSize() int
	GetTLSSkipVerify() bool
}

func (defaultConfiguration) ConcatenateURLPartsToString(array []string) string {
	str := strings.Join(array, "/")
	return str
}

// defaultConfiguration structure is a default implementation of the Configuration interface.
type defaultConfiguration struct {
}

func (defaultConfiguration) GetCentralEGAUsername() string {
	centralEGAUsername := os.Getenv("CENTRAL_EGA_USERNAME")
	if centralEGAUsername == "" {
		log.Fatal(aurora.Red("CENTRAL_EGA_USERNAME environment variable is not set"))
	}
	return centralEGAUsername
}

func (defaultConfiguration) GetCentralEGAPassword() string {
	centralEGAPassword := os.Getenv("CENTRAL_EGA_PASSWORD")
	if centralEGAPassword == "" {
		log.Fatal(aurora.Red("CENTRAL_EGA_PASSWORD environment variable is not set"))
	}
	return centralEGAPassword
}

func (defaultConfiguration) GetLocalEGAInstanceURL() string {
	localEGAInstanceURL := os.Getenv("LOCAL_EGA_INSTANCE_URL")
	if localEGAInstanceURL == "" {
		localEGAInstanceURL = defaultInstanceURL
	}
	if strings.HasSuffix(localEGAInstanceURL, "/") {
		return localEGAInstanceURL[:len(localEGAInstanceURL)-1]
	}
	return localEGAInstanceURL
}

func (defaultConfiguration) GetElixirAAIToken() string {
	elixirAAIToken := currentTokens().AccessToken
	if elixirAAIToken == "" {
		log.Fatal(aurora.Red("ELIXIR_AAI_TOKEN environment variable is not set"))
	}
	return elixirAAIToken
}

// GetElixirAAIRefreshToken returns the optional refresh token used to renew the LS AAI token before it expires.
func (defaultConfiguration) GetElixirAAIRefreshToken() string {
	return currentTokens().RefreshToken
}

// SetElixirAAITokens replaces both tokens after a renewal: for the rest of the run, and in the
// token file for the runs that follow.
func (defaultConfiguration) SetElixirAAITokens(accessToken, refreshToken string) {
	_ = os.Setenv("ELIXIR_AAI_TOKEN", accessToken)
	_ = os.Setenv("ELIXIR_AAI_REFRESH_TOKEN", refreshToken)
	content, err := json.Marshal(tokens{AccessToken: accessToken, RefreshToken: refreshToken})
	if err == nil {
		err = os.WriteFile(TokenFile, content, 0600)
	}
	if err != nil {
		log.Println("Could not save the renewed tokens to " + TokenFile + ": " + err.Error())
	}
}

// currentTokens returns the tokens from the token file, or those from the environment if there
// is no such file or the access token in the environment expires later: after a new login the
// file left by an earlier one is out of date.
func currentTokens() tokens {
	fromEnvironment := tokens{
		AccessToken:  os.Getenv("ELIXIR_AAI_TOKEN"),
		RefreshToken: os.Getenv("ELIXIR_AAI_REFRESH_TOKEN"),
	}
	content, err := os.ReadFile(TokenFile)
	if err != nil {
		return fromEnvironment
	}
	var fromFile tokens
	if err := json.Unmarshal(content, &fromFile); err != nil || fromFile.AccessToken == "" {
		return fromEnvironment
	}
	if expiry(fromEnvironment.AccessToken) > expiry(fromFile.AccessToken) {
		return fromEnvironment
	}
	return fromFile
}

// expiry returns when the token expires as Unix time, or 0 if it does not say.
func expiry(token string) int64 {
	claims := jwt.MapClaims{}
	if _, _, err := new(jwt.Parser).ParseUnverified(token, claims); err != nil {
		return 0
	}
	exp, _ := claims["exp"].(float64)
	return int64(exp)
}

func (dc defaultConfiguration) GetTSDURL() string {
	return dc.tsdAppURL(dc.GetTSDservice())
}

func (dc defaultConfiguration) GetTSDOutboxURL() string {
	return dc.tsdAppURL("egaout")
}

func (dc defaultConfiguration) tsdAppURL(appID string) string {
	return dc.ConcatenateURLPartsToString([]string{
		dc.GetTSDproxyURL(), dc.GetTSDAPIVersion(), dc.GetTSDProjectName(), appID,
	})
}

func (defaultConfiguration) GetTSDproxyURL() string {
	TSDbaseURL := os.Getenv("TSD_PROXY_URL")
	if TSDbaseURL == "" {
		TSDbaseURL = defaultTSDfileAPIproxyURL
	}
	if strings.HasSuffix(TSDbaseURL, "/") {
		return TSDbaseURL[:len(TSDbaseURL)-1]
	}
	return TSDbaseURL
}

func (defaultConfiguration) GetTSDAPIVersion() string {
	return defaultTSDFileAPIVersion
}

func (defaultConfiguration) GetTSDProjectName() string {
	tsdProject := os.Getenv("TSD_PROJ_NAME")
	if tsdProject == "" {
		tsdProject = defaultTSDProject
	}
	return tsdProject
}

func (defaultConfiguration) GetTSDservice() string {
	return defaultTSDService
}

func (defaultConfiguration) GetChunkSize() int {
	chunkSize := os.Getenv("LEGA_COMMANDER_CHUNK_SIZE")
	if chunkSize == "" {
		return defaultChunkSize
	}
	numericChunkSize, err := strconv.Atoi(chunkSize)
	if err != nil {
		return defaultChunkSize
	}
	return numericChunkSize
}

// GetTLSSkipVerify returns true when LEGA_COMMANDER_TLS_SKIP_VERIFY is set to "true".
// This disables TLS certificate verification, intended for testing environments
// where services use self-signed certificates (e.g. e2e docker-compose setup).
func (defaultConfiguration) GetTLSSkipVerify() bool {
	return os.Getenv("LEGA_COMMANDER_TLS_SKIP_VERIFY") == "true"
}

// NewConfiguration constructs Configuration, accepting LocalEGA URL instance and possibly chunk size.
func NewConfiguration() Configuration {
	once.Do(func() {
		instance = &defaultConfiguration{}
	})
	return instance
}
