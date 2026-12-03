package runnerauth_test

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	runnerauth "github.com/Khaymah/dhow/apps/server/internal/Core/RunnerAuth"
)

func FuzzRunnerTokens(f *testing.F) {
	registration, _, err := runnerauth.NewRegistrationToken()
	if err != nil {
		f.Fatal(err)
	}
	access, _, err := runnerauth.NewAccessToken()
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range []string{
		registration,
		access,
		registration + "=",
		registration[:len(registration)-1],
		registration + "A",
		registration[:len(registration)-1] + "B",
		config.RunnerRegistrationTokenPrefix,
		config.RunnerAccessTokenPrefix + strings.Repeat("A", 43),
		config.RunnerAccessTokenPrefix + strings.Repeat("ا", 43),
		" " + registration,
		registration + "\n",
		"",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, token string) {
		raw, ok := runnerauth.ParseRegistrationToken(token)
		if ok {
			if len(raw) != config.RunnerTokenBytes {
				t.Fatalf("a registration token decoded to %d bytes", len(raw))
			}
			if want := config.RunnerRegistrationTokenPrefix + base64.RawURLEncoding.EncodeToString(raw); token != want {
				t.Fatalf("two spellings of one registration token were accepted: %q and %q", token, want)
			}
			if _, sameAsAccess := runnerauth.HashAccessToken(token); sameAsAccess {
				t.Fatal("a registration token was accepted as an access token")
			}
		} else if raw != nil {
			t.Fatal("a refused token came with bytes")
		}
		sum, ok := runnerauth.HashAccessToken(token)
		if ok {
			if len(sum) != 32 || bytes.Equal(sum, make([]byte, 32)) {
				t.Fatalf("an access token hash of the wrong shape: %x", sum)
			}
			if !strings.HasPrefix(token, config.RunnerAccessTokenPrefix) {
				t.Fatalf("an access token without its prefix was accepted: %q", token)
			}
		} else if sum != nil {
			t.Fatal("a refused access token came with a hash")
		}
	})
}
