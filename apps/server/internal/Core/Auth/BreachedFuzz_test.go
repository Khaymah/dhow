package auth_test

import (
	"strings"
	"testing"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
)

func FuzzMatchRange(f *testing.F) {
	const suffix = "003D68EB55068C33ACE09247EE4C639306B"
	for _, s := range []string{
		suffix + ":3\r\n0018A45C4D1DEF81644B54AB7F969B88D65:1\r\n",
		strings.ToLower(suffix) + ":10\n",
		suffix + ":0\n",
		suffix + ":-5\n",
		suffix + ":abc\n",
		suffix + ":\n",
		suffix + "\n",
		":" + suffix + "\n",
		"x" + suffix + ":3\n",
		suffix + ":3",
		strings.Repeat("A", 70000) + "\n" + suffix + ":3\n",
		"\x00" + suffix + ":3\n",
		suffix + " : 3\n",
		suffix + ":99999999999999999999\n",
		"",
	} {
		f.Add(s, suffix)
	}
	f.Add(suffix+":3\n", "")
	f.Fuzz(func(t *testing.T, body, suffix string) {
		hit, err := auth.MatchRange(strings.NewReader(body), suffix)
		if err != nil && hit {
			t.Fatal("a hit together with an error")
		}
		if !hit {
			return
		}
		found := false
		for _, line := range strings.Split(body, "\n") {
			candidate, count, ok := strings.Cut(strings.TrimSpace(line), ":")
			if ok && strings.EqualFold(candidate, suffix) && strings.TrimSpace(count) != "" && !strings.HasPrefix(strings.TrimSpace(count), "-") && strings.TrimSpace(count) != "0" {
				found = true
			}
		}
		if !found {
			t.Fatalf("a password was reported breached without a line that says so: %q", suffix)
		}
	})
}
