package conf

import (
	"os"
	"testing"
	"time"

	"github.com/golang-jwt/jwt"
)

func TestNewConfigurationSameInstance(t *testing.T) {
	t.Setenv("CENTRAL_EGA_USERNAME", "1")
	t.Setenv("CENTRAL_EGA_PASSWORD", "2")
	t.Setenv("ELIXIR_AAI_TOKEN", "3")
	t.Setenv("TSD_PROJ_NAME", "5")
	t.Setenv("TSD_SERV", "6")
	configuration1 := NewConfiguration()
	configuration2 := NewConfiguration()
	if configuration1 != configuration2 {
		t.Error()
	}
}

func TestGetCentralEGAUsername(t *testing.T) {
	t.Setenv("CENTRAL_EGA_USERNAME", "1")
	configuration := NewConfiguration()
	if configuration.GetCentralEGAUsername() != "1" {
		t.Error()
	}
}

func TestGetCentralEGAPassword(t *testing.T) {
	t.Setenv("CENTRAL_EGA_PASSWORD", "2")
	configuration := NewConfiguration()
	if configuration.GetCentralEGAPassword() != "2" {
		t.Error()
	}
}

func TestGetElixirAAIToken(t *testing.T) {
	t.Setenv("ELIXIR_AAI_TOKEN", "3")
	configuration := NewConfiguration()
	if configuration.GetElixirAAIToken() != "3" {
		t.Error()
	}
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

// The token file left by a renewal takes over from the environment, until a new login puts a
// token there that lasts longer.
func TestTokensComeFromTheTokenFileOrTheEnvironment(t *testing.T) {
	older, newer := tokenExpiringIn(t, time.Hour), tokenExpiringIn(t, 24*time.Hour)
	tests := []struct {
		name              string
		token             string // ELIXIR_AAI_TOKEN
		file              string // content of the token file, none if empty
		wantToken         string
		wantFromTokenFile bool
	}{
		{"no token file", older, "", older, false},
		{"token file from a renewal", older, `{"accessToken":"` + newer + `","refreshToken":"file-refresh"}`, newer, true},
		{"token file left by an earlier login", newer, `{"accessToken":"` + older + `","refreshToken":"file-refresh"}`, newer, false},
		{"token file only", "", `{"accessToken":"` + older + `","refreshToken":"file-refresh"}`, older, true},
		{"token file is not JSON", older, "not JSON", older, false},
		{"token file without an access token", older, `{"refreshToken":"file-refresh"}`, older, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("ELIXIR_AAI_TOKEN", test.token)
			t.Setenv("ELIXIR_AAI_REFRESH_TOKEN", "environment-refresh")
			if test.file != "" {
				if err := os.WriteFile(TokenFile, []byte(test.file), 0600); err != nil {
					t.Fatal(err)
				}
			}
			configuration := NewConfiguration()

			if token := configuration.GetElixirAAIToken(); token != test.wantToken {
				t.Errorf("got another access token than expected")
			}
			// The refresh token has to be the one that belongs to the access token.
			wantRefreshToken := "environment-refresh"
			if test.wantFromTokenFile {
				wantRefreshToken = "file-refresh"
			}
			if refreshToken := configuration.GetElixirAAIRefreshToken(); refreshToken != wantRefreshToken {
				t.Errorf("got refresh token %q, want %q", refreshToken, wantRefreshToken)
			}
		})
	}
}

func TestSetElixirAAITokensKeepsThemForThisRunAndTheNext(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("ELIXIR_AAI_TOKEN", "old-access")
	t.Setenv("ELIXIR_AAI_REFRESH_TOKEN", "old-refresh")
	configuration := NewConfiguration()

	configuration.SetElixirAAITokens("new-access", "new-refresh")

	if configuration.GetElixirAAIToken() != "new-access" || configuration.GetElixirAAIRefreshToken() != "new-refresh" {
		t.Error("the new tokens are not the ones in use")
	}
	content, err := os.ReadFile(TokenFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != `{"accessToken":"new-access","refreshToken":"new-refresh"}` {
		t.Errorf("token file holds %s", content)
	}
	info, err := os.Stat(TokenFile)
	if err != nil {
		t.Fatal(err)
	}
	if permissions := info.Mode().Perm(); permissions != 0600 {
		t.Errorf("token file has permissions %o, want it readable by its owner only", permissions)
	}
}

func TestGetTSDAPIVersion(t *testing.T) {
	configuration := NewConfiguration()
	if configuration.GetTSDAPIVersion() != "v1" {
		t.Error()
	}
}

func TestGetTSDProjectName(t *testing.T) {
	t.Setenv("TSD_PROJ_NAME", "5")
	configuration := NewConfiguration()
	if configuration.GetTSDProjectName() != "5" {
		t.Error()
	}
}

func TestGetTSDservice(t *testing.T) {
	configuration := NewConfiguration()
	if configuration.GetTSDservice() != "ega" {
		t.Error()
	}
}

func TestNewConfigurationDefaultInstanceURL(t *testing.T) {
	t.Setenv("LOCAL_EGA_INSTANCE_URL", "")
	configuration := NewConfiguration()
	if configuration.GetLocalEGAInstanceURL() != defaultInstanceURL {
		t.Error()
	}
}

func TestNewConfigurationNonDefaultInstanceURL(t *testing.T) {
	t.Setenv("LOCAL_EGA_INSTANCE_URL", "test/")
	configuration := NewConfiguration()
	if configuration.GetLocalEGAInstanceURL() != "test" {
		t.Error()
	}
}

func TestNewConfigurationDefaultTSDbaseURL(t *testing.T) {
	t.Setenv("TSD_PROXY_URL", "")
	configuration := NewConfiguration()
	if configuration.GetTSDproxyURL() != defaultTSDfileAPIproxyURL {
		t.Error()
	}
}

func TestNewConfigurationNonDefaultTSDbaseURL(t *testing.T) {
	t.Setenv("TSD_PROXY_URL", "test/tsd_base/")
	configuration := NewConfiguration()
	if configuration.GetTSDproxyURL() != "test/tsd_base" {
		t.Error()
	}
}

func TestNewConfigurationDefaultChunkSize(t *testing.T) {
	t.Setenv("LEGA_COMMANDER_CHUNK_SIZE", "")
	configuration := NewConfiguration()
	if configuration.GetChunkSize() != defaultChunkSize {
		t.Error()
	}
}

func TestNewConfigurationNonDefaultChunkSize(t *testing.T) {
	t.Setenv("LEGA_COMMANDER_CHUNK_SIZE", "100")
	configuration := NewConfiguration()
	if configuration.GetChunkSize() != 100 {
		t.Error()
	}
}

func TestNewConfigurationNonNumericChunkSize(t *testing.T) {
	t.Setenv("LEGA_COMMANDER_CHUNK_SIZE", "test")
	configuration := NewConfiguration()
	if configuration.GetChunkSize() != defaultChunkSize {
		t.Error()
	}
}

func TestGetTLSSkipVerifyDefault(t *testing.T) {
	t.Setenv("LEGA_COMMANDER_TLS_SKIP_VERIFY", "")
	configuration := NewConfiguration()
	if configuration.GetTLSSkipVerify() != false {
		t.Error()
	}
}

func TestGetTLSSkipVerifyEnabled(t *testing.T) {
	t.Setenv("LEGA_COMMANDER_TLS_SKIP_VERIFY", "true")
	configuration := NewConfiguration()
	if configuration.GetTLSSkipVerify() != true {
		t.Error()
	}
}

func TestNewConfigurationGetTSDURL(t *testing.T) {
	t.Setenv("TSD_PROXY_URL", "tsd_base/")
	t.Setenv("TSD_PROJ_NAME", "tsd_project")
	configuration := NewConfiguration()
	if configuration.GetTSDURL() != "tsd_base/v1/tsd_project/ega" {
		t.Error()
	}
	t.Setenv("TSD_PROJ_NAME", "")
	configuration = NewConfiguration()
	if configuration.GetTSDURL() != "tsd_base/v1/p969/ega" {
		t.Error()
	}
}
