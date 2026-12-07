package relgit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/relgit"
	"github.com/Khaymah/dhow/deploy/release/relgit/repotest"
)

func TestParseTag(t *testing.T) {
	cases := []struct {
		tag  string
		want relgit.Version
		ok   bool
	}{
		{"v1.2.3", relgit.Version{Major: 1, Minor: 2, Patch: 3}, true},
		{"v0.0.1-rc.1", relgit.Version{Patch: 1, Pre: "rc.1"}, true},
		{"1.2.3", relgit.Version{}, false},
		{"v1.2", relgit.Version{}, false},
		{"v01.2.3", relgit.Version{}, false},
		{"v1.2.3-", relgit.Version{}, false},
		{"v1.2.3-rc 1", relgit.Version{}, false},
		{"--output=/tmp/x", relgit.Version{}, false},
		{"v1.2.3; rm -rf /", relgit.Version{}, false},
		{"v1.2.99999999999", relgit.Version{}, false},
		{"", relgit.Version{}, false},
	}
	for _, c := range cases {
		got, err := relgit.ParseTag(c.tag)
		if !c.ok {
			require.ErrorIs(t, err, relgit.ErrTag, c.tag)
			continue
		}
		require.NoError(t, err, c.tag)
		assert.Equal(t, c.want, got)
		assert.Equal(t, c.tag, got.Tag())
	}
}

func TestKindOf(t *testing.T) {
	v := func(tag string) relgit.Version {
		parsed, err := relgit.ParseTag(tag)
		require.NoError(t, err)
		return parsed
	}
	tags := []relgit.Version{v("v0.1.0"), v("v0.1.1"), v("v1.0.0"), v("v1.1.0-rc.1"), v("v1.2.0")}
	cases := []struct {
		release string
		prev    string
		kind    relgit.Kind
	}{
		{"v0.0.1", "", relgit.KindInitial},
		{"v0.1.0-rc.1", "", relgit.KindInitial},
		{"v0.1.2", "v0.1.1", relgit.KindPatch},
		{"v0.2.0", "v0.1.1", relgit.KindMinor},
		{"v1.0.0", "v0.1.1", relgit.KindMajor},
		{"v1.1.0", "v1.0.0", relgit.KindMinor},
		{"v1.1.0-rc.2", "v1.0.0", relgit.KindMinor},
		{"v1.2.1", "v1.2.0", relgit.KindPatch},
		{"v2.0.0", "v1.2.0", relgit.KindMajor},
	}
	for _, c := range cases {
		release := v(c.release)
		prev, ok := relgit.Previous(tags, release)
		if c.prev == "" {
			assert.False(t, ok, c.release)
		} else {
			assert.Equal(t, v(c.prev), prev, c.release)
		}
		assert.Equal(t, c.kind, relgit.KindOf(prev, ok, release), c.release)
	}
}

func TestTagsSkipsForeignNames(t *testing.T) {
	repo := repotest.New(t)
	repo.Commit("chore: first", map[string]string{"a.txt": "a"})
	for _, name := range []string{"v0.1.0", "v0.2.0-rc.1", "vnext", "v1"} {
		repo.Tag(name)
	}
	tags, err := relgit.Tags(context.Background(), repo.Dir)
	require.NoError(t, err)
	assert.ElementsMatch(t, []relgit.Version{{Minor: 1}, {Minor: 2, Pre: "rc.1"}}, tags)
}

func TestGitReportsFailure(t *testing.T) {
	_, err := relgit.Git(context.Background(), t.TempDir(), "log")
	require.Error(t, err)
}
