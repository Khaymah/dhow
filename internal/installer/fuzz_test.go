package installer_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/Khaymah/dhow/internal/installer"
)

func FuzzParseEnv(f *testing.F) {
	for _, s := range []string{
		"A=1\nB=2\n",
		"# note\n\nA = \"x y\"\nB='z'\n",
		"KEY=a=b=c\n",
		"NOEQUALS\n=novalue\n",
		"A=\"q\"\n",
		"A=1\r\nB=2\r\n",
		"\xef\xbb\xbfA=1\n",
		"مفتاح=قيمة\n",
		strings.Repeat("K=v\n", 64),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		entries := installer.ParseEnv(data)
		for _, e := range entries {
			if strings.ContainsAny(e.Key+e.Value, "\n") {
				t.Fatalf("an entry spans lines: %q", e)
			}
			if strings.Contains(e.Key, "=") {
				t.Fatalf("a key holds the separator: %q", e.Key)
			}
		}
		rendered := installer.RenderEnv(nil, entries)
		if again := installer.RenderEnv(nil, installer.ParseEnv(rendered)); !bytes.Equal(again, rendered) {
			t.Fatalf("a rendered env file changes when it is read and rendered again: %q then %q", rendered, again)
		}
	})
}

func FuzzRenderEnvRoundTrip(f *testing.F) {
	for _, s := range []string{"", "plain", `"q"`, `'q'`, `a"b`, `a\"b`, `\`, `x\`, " lead", "trail ", "a=b", "#c", `"`, `""`, "$HOME", "`x`", "مرحبا", `'`, `a'b"c\d`, `'a`, `"a`} {
		f.Add("K", s)
	}
	f.Fuzz(func(t *testing.T, key, value string) {
		entries := []installer.EnvEntry{{Key: key, Value: value}}
		if key == "" || strings.TrimSpace(key) != key || strings.ContainsAny(key, "= \t\r\n\x00") || strings.HasPrefix(key, "#") || strings.ContainsAny(value, "\r\n\x00") {
			return
		}
		got := installer.ParseEnv(installer.RenderEnv(entries, nil))
		if len(got) != 1 || got[0] != entries[0] {
			t.Fatalf("an entry changes when it is written and read back: %q then %q", entries, got)
		}
	})
}

func FuzzParseOSRelease(f *testing.F) {
	for _, s := range []string{
		"ID=ubuntu\nVERSION_ID=\"24.04\"\nVERSION_CODENAME=noble\nPRETTY_NAME=\"Ubuntu 24.04 LTS\"\n",
		"ID=rocky\nVERSION_ID=\"9.4\"\n",
		"ID=fedora\nVERSION_ID=41\n",
		"ID=\"DEBIAN\"\n",
		"ID=\nVERSION_ID\n=\n",
		"ID='ubuntu\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		d := installer.ParseOSRelease(data)
		if d.ID != strings.ToLower(d.ID) {
			t.Fatalf("the id is not lowercase: %q", d.ID)
		}
		if d.EL && d.Fedora {
			t.Fatal("a system is both EL and Fedora")
		}
		if (d.EL || d.Fedora) && d.Family != installer.FamilyDnf {
			t.Fatalf("an EL or Fedora system is not in the dnf family: %v", d.Family)
		}
		if d.PrettyName == "" && strings.TrimSpace(d.ID+" "+d.VersionID) != "" {
			t.Fatal("the pretty name is empty although the id is known")
		}
		_ = installer.MajorVersion(d.VersionID)
	})
}

func FuzzParseMemTotal(f *testing.F) {
	for _, s := range []string{
		"MemTotal:       16384000 kB\nMemFree: 1 kB\n",
		"MemTotal: 0 kB\n",
		"MemTotal: 18446744073709551615 kB\n",
		"MemTotal: 18014398509481984 kB\n",
		"MemTotal: -1 kB\n",
		"MemTotal:\n",
		"memtotal: 5 kB\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if got := installer.ParseMemTotal(data); got > 1<<64-1<<10 || got&(1<<10-1) != 0 {
			t.Fatalf("an impossible memory size: %d", got)
		}
	})
}

type fuzzAnswers struct {
	Lang string   `yaml:"lang"`
	Port int      `yaml:"port"`
	Tags []string `yaml:"tags"`
	Sub  struct {
		On bool `yaml:"on"`
	} `yaml:"sub"`
}

func FuzzDecodeAnswers(f *testing.F) {
	for _, s := range []string{
		"lang: ar\nport: 8080\n",
		"",
		"---\nlang: ar\n---\nlang: en\n",
		"lang: ar\nunknown: 1\n",
		"tags: [a, b]\nsub:\n  on: true\n",
		"a: &a [*a]\n",
		"lang: !!binary Zm9v\n",
		"port: 99999999999999999999\n",
		strings.Repeat("lang: x\n", 4) + strings.Repeat(" ", 70<<10),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var a fuzzAnswers
		err := installer.DecodeAnswers(bytes.NewReader(data), &a)
		if len(data) > installer.MaxAnswersBytes && !errors.Is(err, installer.ErrInvalidAnswers) {
			t.Fatalf("a file of %d bytes was not refused as invalid: %v", len(data), err)
		}
		if err != nil {
			return
		}
		out, err := installer.EncodeAnswers("", a)
		if err != nil {
			t.Fatalf("answers that decoded cannot be encoded: %v", err)
		}
		var back fuzzAnswers
		if err := installer.DecodeAnswers(bytes.NewReader(out), &back); err != nil {
			t.Fatalf("answers that were encoded are refused: %v", err)
		}
		if back.Lang != a.Lang || back.Port != a.Port || back.Sub != a.Sub || len(back.Tags) != len(a.Tags) {
			t.Fatalf("answers changed in a round trip: %+v then %+v", a, back)
		}
	})
}
