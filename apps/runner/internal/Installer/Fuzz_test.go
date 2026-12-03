package installer

import (
	"strings"
	"testing"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
)

func FuzzParseAnswers(f *testing.F) {
	for _, s := range []string{
		"url: https://dhow.example.com\n",
		"url: https://dhow.example.com/\nname: runner-1\ncapacity: 4\ndriver: PODMAN\nidentity: Encrypted\nlang: AR\n",
		"url: http://localhost:8080\ndev: true\nserver_origin: http://localhost:8080\n",
		"url: https://dhow.example.com\nenv:\n  DHOW_RUNNER_MAX_CPU: \"2\"\n  DHOW_RUNNER_LOG_LEVEL: debug\n",
		"url: https://dhow.example.com\nenv:\n  DHOW_RUNNER_MAX_CPU: \"2\\nDHOW_RUNNER_URL=https://evil.example.com\"\n",
		"url: https://dhow.example.com\nenv:\n  DHOW_RUNNER_URL: https://evil.example.com\n",
		"url: https://dhow.example.com\nenv:\n  PATH: /tmp\n",
		"url: https://dhow.example.com\nca_file: relative/ca.pem\n",
		"url: https://dhow.example.com\ntoken_file: \"-\"\n",
		"url: https://dhow.example.com\nname: \"" + strings.Repeat("ا", 101) + "\"\n",
		"url: https://dhow.example.com\ncapacity: 17\n",
		"url: https://dhow.example.com\nunknown: 1\n",
		"url: \"https://dhow.example.com /\"\n",
		"url: https://dhow.example.com\nserver_origin: \"https://dhow.example.com /\"\n",
		"url: https://dhow.example.com\nenv:\n  DHOW_RUNNER_MAX_CPU: 0DHOW_RUNNER_URL=\n",
		"",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data string) {
		a, err := ParseAnswers(strings.NewReader(data))
		if err != nil {
			return
		}
		if err := a.Validate(); err != nil {
			t.Fatalf("answers that parsed do not validate: %v", err)
		}
		managed := a.ManagedEnv()
		settable := config.SettableEnv()
		for _, e := range managed {
			if !safeEnvValue(e.Value) || strings.ContainsAny(e.Key, "\r\n= ") {
				t.Fatalf("an unsafe environment entry: %q", e)
			}
			known := false
			for _, k := range settable {
				known = known || k == e.Key
			}
			if !known {
				t.Fatalf("an environment entry that is not a runner setting: %q", e.Key)
			}
		}
		rendered := RenderEnv(a, []byte("DHOW_RUNNER_URL=https://old.example.com\nOTHER=1\n"))
		get := EnvGetter(rendered)
		if get(config.EnvURL) != a.URL {
			t.Fatalf("the rendered file does not carry the answered address: %q then %q", a.URL, get(config.EnvURL))
		}
		if get("OTHER") != "1" {
			t.Fatal("an unmanaged entry was lost")
		}
		addressLines := 0
		for line := range strings.SplitSeq(string(rendered), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), config.EnvURL+"=") {
				addressLines++
			}
		}
		if addressLines != 1 {
			t.Fatalf("the address is set more than once: %q", rendered)
		}
		out, err := a.Marshal()
		if err != nil {
			t.Fatalf("answers that parsed cannot be written: %v", err)
		}
		back, err := ParseAnswers(strings.NewReader(string(out)))
		if err != nil {
			t.Fatalf("answers that were written are refused: %v\n%s", err, out)
		}
		if back.TokenFile != "" {
			t.Fatalf("the token file path was written: %q", out)
		}
		again, err := back.Marshal()
		if err != nil || string(again) != string(out) {
			t.Fatalf("the written form is not stable: %q then %q", out, again)
		}
	})
}
