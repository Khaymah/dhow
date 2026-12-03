package checkout

import (
	"strings"
	"testing"

	"github.com/Khaymah/dhow/internal/gitref"
	"github.com/Khaymah/dhow/internal/gitsource"
)

func FuzzParsePlan(f *testing.F) {
	sha := strings.Repeat("a", 40)
	f.Add("https://github.com/org/repo.git", "refs/heads/main", sha, "1", "1")
	f.Add("ssh://git@example.com/org/repo.git", "refs/tags/v1", strings.Repeat("b", 64), "50", "")
	f.Add("git@example.com:org/repo.git", "refs/heads/main", sha, "1", "0")
	f.Add("https://user:pass@example.com/repo.git", "refs/heads/main", sha, "1", "1")
	f.Add("-oProxyCommand=x", "refs/heads/main", sha, "1", "1")
	f.Add("https://example.com/repo.git", "--upload-pack=x", sha, "1", "1")
	f.Add("https://example.com/repo.git", "refs/heads/main", "--"+sha[2:], "1", "1")
	f.Add("https://example.com/repo.git", "refs/heads/main", sha, "0", "1")
	f.Add("https://example.com/repo.git", "refs/heads/main", sha, "99999999999999999999", "1")
	f.Add("https://example.com/repo.git", "refs/heads/main", sha, " 1", "1")
	f.Add("https://example.com/repo.git", "refs/heads/main", sha, "+1", "1")
	f.Add("https://مثال.com/repo.git", "refs/heads/مفرع", sha, "1", "1")
	f.Add("", "", "", "", "")
	f.Fuzz(func(t *testing.T, url, ref, sha, depth, credential string) {
		values := map[string]string{EnvURL: url, EnvRef: ref, EnvSha: sha, EnvDepth: depth, EnvCredential: credential}
		p, err := parsePlan(func(k string) string { return values[k] })
		if err != nil {
			return
		}
		if p.url.String() != url {
			t.Fatalf("the plan holds a different address than the one given: %q then %q", url, p.url.String())
		}
		if strings.HasPrefix(url, "-") || strings.HasPrefix(ref, "-") || strings.HasPrefix(sha, "-") {
			t.Fatalf("a value that git would read as an option was accepted: %q %q %q", url, ref, sha)
		}
		if _, err := gitref.Parse(p.ref); err != nil || gitref.CheckSha(p.sha) != nil {
			t.Fatalf("the plan holds an invalid ref or commit: %q %q", p.ref, p.sha)
		}
		if p.depth < 1 || p.depth > gitsource.MaxDepth {
			t.Fatalf("a depth outside its range: %d from %q", p.depth, depth)
		}
		if p.credential != (credential == "1") {
			t.Fatal("the credential flag does not follow the input")
		}
	})
}
