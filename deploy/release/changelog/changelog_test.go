package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/relgit/repotest"
)

func TestParseSubject(t *testing.T) {
	cases := []struct {
		subject string
		want    entry
		ok      bool
	}{
		{"feat: add the feed (#12)", entry{"feat", "add the feed", "12"}, true},
		{"fix(server): close the leak (#7)", entry{"fix", "close the leak", "7"}, true},
		{"perf!: faster logs", entry{"perf", "faster logs", ""}, true},
		{"security(auth): reject replays (#900)", entry{"security", "reject replays", "900"}, true},
		{"deprecate: the old flag (#3)", entry{"deprecate", "the old flag", "3"}, true},
		{"chore: bump (#4)", entry{}, false},
		{"docs: words (#5)", entry{}, false},
		{"Merge pull request #1 from x/y", entry{}, false},
		{"feat: (#8)", entry{}, false},
		{"feat:nospace", entry{}, false},
		{"", entry{}, false},
	}
	for _, c := range cases {
		got, ok := parseSubject(c.subject)
		assert.Equal(t, c.ok, ok, c.subject)
		if c.ok {
			assert.Equal(t, c.want, got, c.subject)
		}
	}
}

func TestEscape(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"*bold* and _it_", `\*bold\* and \_it\_`},
		{"[x](https://evil.example)", "\\[x\\](https:\u200b//evil.example)"},
		{"<script>alert(1)</script>", `\<script\>alert(1)\</script\>`},
		{"![img](u)", `\!\[img\](u)`},
		{"ping @someone", "ping @\u200bsomeone"},
		{"a `code` | pipe ~ tilde & amp", "a \\`code\\` \\| pipe \\~ tilde \\& amp"},
		{"line\nbreak\r\n\ttab", "line break tab"},
		{"\x00\x1b[31mred", `\[31mred`},
		{"  padded  ", "padded"},
		{"see https://evil.example/x and www.evil.example", "see https:\u200b//evil.example/x and www\u200b.evil.example"},
		{"WWW.Evil.example", "WWW\u200b.Evil.example"},
		{"fixes #123 and org/repo#45 but not #x", "fixes #\u200b123 and org/repo#\u200b45 but not #x"},
		{"rtl\u202eoverride\u200bzero", "rtloverridezero"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, escape(c.in), c.in)
	}
}

func TestEscapeTruncates(t *testing.T) {
	long := string(bytes.Repeat([]byte("a"), 500))
	got := escape(long)
	assert.Len(t, got, maxDescription+3)
	assert.Equal(t, "...", got[len(got)-3:])
}

func releaseRepo(t *testing.T) *repotest.Repo {
	t.Helper()
	repo := repotest.New(t)
	repo.Commit("feat: before the first tag (#1)", map[string]string{"a.txt": "a"})
	repo.Tag("v0.1.0")
	repo.Commit("feat: add the *feed* (#10)", map[string]string{"b.txt": "b"})
	repo.Commit("fix(server): stop the [leak](https://evil.example) (#11)", map[string]string{"c.txt": "c"})
	repo.Commit("chore: tidy (#12)", map[string]string{"d.txt": "d"})
	repo.Commit("security: reject @everyone replays (#13)", map[string]string{"e.txt": "e"})
	repo.Commit("perf: faster\x01 logs", map[string]string{"f.txt": "f"})
	repo.Commit("deprecate: the old flag (#14)", map[string]string{"g.txt": "g"})
	repo.Tag("v0.2.0")
	return repo
}

func TestBuildGroupsCommitsSincePreviousTag(t *testing.T) {
	repo := releaseRepo(t)
	body, err := build(context.Background(), repo.Dir, "v0.2.0", "", "Khaymah/dhow", "")
	require.NoError(t, err)
	want := "### Features\n\n- add the \\*feed\\* (#10)\n\n" +
		"### Fixes\n\n- stop the \\[leak\\](https:\u200b//evil.example) (#11)\n\n" +
		"### Performance\n\n- faster logs\n\n" +
		"### Security\n\n- reject @\u200beveryone replays (#13)\n\n" +
		"### Deprecations\n\n- the old flag (#14)\n\n" +
		"**Full changelog**: https://github.com/Khaymah/dhow/compare/v0.1.0...v0.2.0\n"
	assert.Equal(t, want, body)
}

func TestRecordSeparatorInASubjectDoesNotFakeEntries(t *testing.T) {
	repo := repotest.New(t)
	repo.Commit("feat: real\x1efeat: fake (#9)", map[string]string{"a.txt": "a"})
	repo.Tag("v0.1.0")
	body, err := build(context.Background(), repo.Dir, "v0.1.0", "", "Khaymah/dhow", "")
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(body, "\n- "))
}

func TestBuildFirstReleaseListsEverything(t *testing.T) {
	repo := releaseRepo(t)
	body, err := build(context.Background(), repo.Dir, "v0.1.0", "", "Khaymah/dhow", "")
	require.NoError(t, err)
	assert.Equal(t, "### Features\n\n- before the first tag (#1)\n\n**Full changelog**: https://github.com/Khaymah/dhow/commits/v0.1.0\n", body)
}

func TestBuildExplicitFromAndEmptyRelease(t *testing.T) {
	repo := releaseRepo(t)
	repo.Commit("docs: only docs (#20)", nil)
	repo.Tag("v0.2.1")
	body, err := build(context.Background(), repo.Dir, "v0.2.1", "v0.2.0", "Khaymah/dhow", "")
	require.NoError(t, err)
	assert.Equal(t, "No user-facing changes in this release.\n\n**Full changelog**: https://github.com/Khaymah/dhow/compare/v0.2.0...v0.2.1\n", body)
}

func TestBuildRejectsBadInput(t *testing.T) {
	repo := releaseRepo(t)
	cases := []struct{ name, tag, from, repo string }{
		{"a branch name", "main", "", "Khaymah/dhow"},
		{"an option as the tag", "--all", "", "Khaymah/dhow"},
		{"an option as from", "v0.2.0", "--output=/tmp/x", "Khaymah/dhow"},
		{"a tag that does not exist", "v9.9.9", "", "Khaymah/dhow"},
		{"a bad repository", "v0.2.0", "", "a b/c"},
		{"a repository with a quote", "v0.2.0", "", `x"/y`},
	}
	for _, c := range cases {
		_, err := build(context.Background(), repo.Dir, c.tag, c.from, c.repo, "")
		assert.Error(t, err, c.name)
	}
}

func TestRunWritesBodyAndReportsErrors(t *testing.T) {
	repo := releaseRepo(t)
	var stdout, stderr bytes.Buffer
	assert.Equal(t, 0, run(context.Background(), []string{"-dir", repo.Dir, "-tag", "v0.2.0"}, &stdout, &stderr))
	assert.Contains(t, stdout.String(), "### Features")
	assert.Empty(t, stderr.String())

	stdout.Reset()
	assert.Equal(t, 1, run(context.Background(), []string{"-dir", repo.Dir, "-tag", "nope"}, &stdout, &stderr))
	assert.Empty(t, stdout.String())
	assert.Contains(t, stderr.String(), "changelog:")

	assert.Equal(t, 2, run(context.Background(), []string{"-bogus"}, &stdout, &stderr))
	assert.Equal(t, 2, run(context.Background(), []string{"extra"}, &stdout, &stderr))
}
