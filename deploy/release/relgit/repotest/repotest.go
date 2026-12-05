package repotest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/relgit"
)

type Repo struct {
	Dir string
	t   *testing.T
}

func New(t *testing.T) *Repo {
	t.Helper()
	repo := &Repo{Dir: t.TempDir(), t: t}
	repo.Git("init", "--quiet", "--initial-branch=main")
	return repo
}

func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	base := []string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false", "-c", "core.hooksPath=/dev/null"}
	out, err := relgit.Git(context.Background(), r.Dir, append(base, args...)...)
	require.NoError(r.t, err)
	return out
}

func (r *Repo) Write(rel, content string) {
	r.t.Helper()
	path := filepath.Join(r.Dir, filepath.FromSlash(rel))
	require.NoError(r.t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(r.t, os.WriteFile(path, []byte(content), 0o600))
}

func (r *Repo) Commit(subject string, files map[string]string) {
	r.t.Helper()
	if len(files) == 0 {
		r.Git("commit", "--quiet", "--allow-empty", "-m", subject)
		return
	}
	for rel, content := range files {
		r.Write(rel, content)
	}
	r.Git("add", "--all")
	r.Git("commit", "--quiet", "-m", subject)
}

func (r *Repo) Tag(name string) { r.Git("tag", name) }
