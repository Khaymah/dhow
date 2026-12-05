package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/relgit"
	"github.com/Khaymah/dhow/deploy/release/relgit/repotest"
)

const (
	migrationsDir = "db/migrations"
	arNotes       = "# داو\n\n## أهم التغييرات\n\n- شيء.\n\n## إصلاحات أمنية\n\nلا شيء.\n\n## إجراءات مطلوبة\n\nلا شيء.\n\n## ما سيتوقف لاحقًا\n\nلا شيء.\n"
	enNotes       = "# Dhow\n\n## Highlights\n\n- A thing.\n\n## Security fixes\n\nNone.\n\n## Actions required\n\nNone.\n\n## Deprecations\n\nNone.\n"
)

func notes(version string) map[string]string {
	return map[string]string{
		"docs/releases/" + version + ".md":    arNotes,
		"docs/en/releases/" + version + ".md": enNotes,
	}
}

func merge(parts ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, part := range parts {
		for k, v := range part {
			out[k] = v
		}
	}
	return out
}

func migrationFile(n int, directives string) map[string]string {
	return map[string]string{fmt.Sprintf("%s/%05d_change.sql", migrationsDir, n): directives + "-- +goose Up\nSELECT 1;\n"}
}

func baseRepo(t *testing.T) *repotest.Repo {
	t.Helper()
	repo := repotest.New(t)
	repo.Commit("feat: first (#1)", merge(notes("0.1.0"), migrationFile(1, "-- dhow:phase expand\n"), migrationFile(2, "-- dhow:phase contract\n-- dhow:floor 0.0.0\n")))
	repo.Tag("v0.1.0")
	return repo
}

func evaluateTag(t *testing.T, repo *repotest.Repo, tag string) (relgit.Kind, string, []string) {
	t.Helper()
	to, err := relgit.ParseTag(tag)
	require.NoError(t, err)
	kind, previous, failures, err := evaluate(context.Background(), repo.Dir, migrationsDir, to)
	require.NoError(t, err)
	return kind, previous, failures
}

func TestFirstReleasePassesWithGrandfatheredFloor(t *testing.T) {
	kind, previous, failures := evaluateTag(t, baseRepo(t), "v0.1.0")
	assert.Equal(t, relgit.KindInitial, kind)
	assert.Empty(t, previous)
	assert.Empty(t, failures)
}

func TestPatchGate(t *testing.T) {
	cases := []struct {
		name    string
		files   map[string]string
		failure string
	}{
		{"an expand migration passes", migrationFile(3, "-- dhow:phase expand\n"), ""},
		{"no migration passes", map[string]string{"x.txt": "x"}, ""},
		{"a contract migration stops the release", migrationFile(3, "-- dhow:phase contract\n-- dhow:floor 0.1.0\n"), "00003_change.sql has the phase contract"},
		{"a migration with no phase stops the release", migrationFile(3, ""), "00003_change.sql has the phase (none)"},
		{"two phases stop the release", migrationFile(3, "-- dhow:phase expand\n-- dhow:phase contract\n"), "00003_change.sql has the phase expand, contract"},
		{"a phase in upper case still counts", migrationFile(3, "-- DHOW:PHASE EXPAND\n"), ""},
	}
	for _, c := range cases {
		repo := baseRepo(t)
		repo.Commit("fix: patch (#2)", merge(c.files, notes("0.1.1")))
		repo.Tag("v0.1.1")
		kind, previous, failures := evaluateTag(t, repo, "v0.1.1")
		assert.Equal(t, relgit.KindPatch, kind, c.name)
		assert.Equal(t, "v0.1.0", previous, c.name)
		if c.failure == "" {
			assert.Empty(t, failures, c.name)
			continue
		}
		require.Len(t, failures, 1, c.name)
		assert.Contains(t, failures[0], c.failure, c.name)
	}
}

func TestMinorMayContractWithAnExistingFloor(t *testing.T) {
	repo := baseRepo(t)
	repo.Commit("feat: minor (#3)", merge(migrationFile(3, "-- dhow:phase contract\n-- dhow:floor 0.1.0\n"), notes("0.2.0")))
	repo.Tag("v0.2.0")
	kind, _, failures := evaluateTag(t, repo, "v0.2.0")
	assert.Equal(t, relgit.KindMinor, kind)
	assert.Empty(t, failures)
}

func TestFloorMustPointAtAnExistingTag(t *testing.T) {
	cases := []struct {
		floor   string
		failure string
	}{
		{"0.1.0", ""},
		{"0.0.0", ""},
		{"0.1.5", "does not match an existing tag v0.1.5"},
		{"3.0.0", "newer than the release"},
		{"0.1", "must be X.Y.Z"},
		{"v0.1.0", "must be X.Y.Z"},
		{"0.1.0-rc.1", "must be X.Y.Z"},
	}
	for _, c := range cases {
		repo := baseRepo(t)
		repo.Commit("feat: minor (#3)", merge(migrationFile(3, "-- dhow:phase contract\n-- dhow:floor "+c.floor+"\n"), notes("0.2.0")))
		repo.Tag("v0.2.0")
		_, _, failures := evaluateTag(t, repo, "v0.2.0")
		if c.failure == "" {
			assert.Empty(t, failures, c.floor)
			continue
		}
		require.Len(t, failures, 1, c.floor)
		assert.Contains(t, failures[0], c.failure, c.floor)
	}
}

func TestNotesGate(t *testing.T) {
	cases := []struct {
		name    string
		files   map[string]string
		failure string
	}{
		{"both languages pass", notes("0.1.1"), ""},
		{"no files", map[string]string{"x.txt": "x"}, "docs/releases/0.1.1.md is missing"},
		{"no English file", map[string]string{"docs/releases/0.1.1.md": arNotes}, "docs/en/releases/0.1.1.md is missing"},
		{"no Arabic file", map[string]string{"docs/en/releases/0.1.1.md": enNotes}, "docs/releases/0.1.1.md is missing"},
		{"a missing heading", merge(notes("0.1.1"), map[string]string{"docs/en/releases/0.1.1.md": strings.Replace(enNotes, "## Deprecations\n\nNone.\n", "", 1)}), "headings must be exactly"},
		{"headings out of order", merge(notes("0.1.1"), map[string]string{"docs/releases/0.1.1.md": "# x\n\n## إصلاحات أمنية\n\na\n\n## أهم التغييرات\n\nb\n\n## إجراءات مطلوبة\n\nc\n\n## ما سيتوقف لاحقًا\n\nd\n"}), "headings must be exactly"},
		{"English headings in the Arabic file", merge(notes("0.1.1"), map[string]string{"docs/releases/0.1.1.md": enNotes}), "headings must be exactly"},
		{"an extra heading", merge(notes("0.1.1"), map[string]string{"docs/en/releases/0.1.1.md": enNotes + "\n## Extra\n\nx\n"}), "headings must be exactly"},
		{"an empty section", merge(notes("0.1.1"), map[string]string{"docs/en/releases/0.1.1.md": strings.Replace(enNotes, "None.\n\n## Actions", "\n## Actions", 1)}), `the section "Security fixes" is empty`},
		{"a heading inside a code block is ignored", merge(notes("0.1.1"), map[string]string{"docs/en/releases/0.1.1.md": strings.Replace(enNotes, "- A thing.", "```\n## Fake\n```", 1)}), ""},
	}
	for _, c := range cases {
		repo := baseRepo(t)
		repo.Commit("fix: patch (#2)", c.files)
		repo.Tag("v0.1.1")
		_, _, failures := evaluateTag(t, repo, "v0.1.1")
		if c.failure == "" {
			assert.Empty(t, failures, c.name)
			continue
		}
		require.NotEmpty(t, failures, c.name)
		assert.Contains(t, strings.Join(failures, "\n"), c.failure, c.name)
	}
}

func TestPrereleaseUsesTheNotesOfItsCoreVersion(t *testing.T) {
	repo := baseRepo(t)
	repo.Commit("feat: next (#4)", notes("0.2.0"))
	repo.Tag("v0.2.0-rc.1")
	kind, previous, failures := evaluateTag(t, repo, "v0.2.0-rc.1")
	assert.Equal(t, relgit.KindMinor, kind)
	assert.Equal(t, "v0.1.0", previous)
	assert.Empty(t, failures)
}

func TestShippedNotesFollowTheTemplate(t *testing.T) {
	for _, locale := range notesLocales {
		dir := filepath.Join("..", "..", "..", filepath.FromSlash(locale.Dir))
		files, err := filepath.Glob(filepath.Join(dir, "*.md"))
		require.NoError(t, err)
		require.NotEmpty(t, files, locale.Dir)
		for _, file := range files {
			text, readErr := os.ReadFile(file)
			require.NoError(t, readErr)
			assert.Empty(t, checkNotesText(file, string(text), locale.Headings), file)
		}
	}
}

func TestReleasedMigrationsAreImmutableAndRenamesCount(t *testing.T) {
	old := fmt.Sprintf("%s/%05d_change.sql", migrationsDir, 1)
	cases := []struct {
		name    string
		act     func(*repotest.Repo)
		failure string
	}{
		{"a modified migration", func(r *repotest.Repo) {
			r.Commit("fix: edit (#2)", merge(map[string]string{old: "-- dhow:phase expand\n-- +goose Up\nSELECT 2;\n"}, notes("0.1.1")))
		}, "00001_change.sql was modified"},
		{"a deleted migration", func(r *repotest.Repo) {
			r.Git("rm", "--quiet", old)
			r.Commit("fix: drop (#2)", notes("0.1.1"))
		}, "00001_change.sql was deleted"},
		{"a renamed contract migration is still new", func(r *repotest.Repo) {
			r.Git("mv", migrationsDir+"/00002_change.sql", migrationsDir+"/00009_other.sql")
			r.Commit("fix: rename (#2)", notes("0.1.1"))
		}, "00002_change.sql was deleted"},
		{"a non-ASCII name is read", func(r *repotest.Repo) {
			r.Commit("fix: add (#2)", merge(map[string]string{migrationsDir + "/00003_\u00e9t\u00e9.sql": "-- dhow:phase contract\n-- +goose Up\nSELECT 1;\n"}, notes("0.1.1")))
		}, "00003_\u00e9t\u00e9.sql has the phase contract"},
		{"a malformed directive", func(r *repotest.Repo) {
			r.Commit("fix: add (#2)", merge(migrationFile(3, "-- dhow:phase expand\n-- dhow:floor 0.1.0 x\n"), notes("0.1.1")))
		}, "bad dhow directive"},
	}
	for _, c := range cases {
		repo := baseRepo(t)
		c.act(repo)
		repo.Tag("v0.1.1")
		_, _, failures := evaluateTag(t, repo, "v0.1.1")
		require.NotEmpty(t, failures, c.name)
		assert.Contains(t, strings.Join(failures, "\n"), c.failure, c.name)
	}
}

func TestTheTagMustPointAtTheExpectedCommitAndNotAtABranch(t *testing.T) {
	repo := baseRepo(t)
	repo.Commit("fix: next (#2)", notes("0.1.1"))
	repo.Tag("v0.1.1")
	head := strings.TrimSpace(repo.Git("rev-parse", "HEAD"))
	repo.Git("branch", "v0.1.2")
	repo.Tag("v0.1.2")
	repo.Commit("fix: later (#3)", nil)
	repo.Git("branch", "-f", "v0.1.2", "HEAD")
	var stdout, stderr bytes.Buffer
	args := []string{"-dir", repo.Dir, "-migrations", migrationsDir}
	assert.Equal(t, 0, run(context.Background(), append(args, "-tag", "v0.1.1", "-sha", head), &stdout, &stderr))
	stderr.Reset()
	assert.Equal(t, 1, run(context.Background(), append(args, "-tag", "v0.1.1", "-sha", strings.Repeat("a", 40)), &stdout, &stderr))
	assert.Contains(t, stderr.String(), "points at")
	assert.Equal(t, 1, run(context.Background(), append(args, "-tag", "v0.1.1", "-sha", "main"), &stdout, &stderr))
	stderr.Reset()
	assert.Equal(t, 1, run(context.Background(), append(args, "-tag", "v0.1.2", "-sha", strings.TrimSpace(repo.Git("rev-parse", "HEAD"))), &stdout, &stderr))
	assert.Contains(t, stderr.String(), "points at")
}

func TestEvaluateRejectsAMissingTag(t *testing.T) {
	repo := baseRepo(t)
	to, err := relgit.ParseTag("v9.9.9")
	require.NoError(t, err)
	_, _, _, err = evaluate(context.Background(), repo.Dir, migrationsDir, to)
	require.Error(t, err)
}

func TestRun(t *testing.T) {
	repo := baseRepo(t)
	repo.Commit("fix: patch (#2)", merge(migrationFile(3, "-- dhow:phase contract\n"), notes("0.1.1")))
	repo.Tag("v0.1.1")
	var stdout, stderr bytes.Buffer
	args := []string{"-dir", repo.Dir, "-migrations", migrationsDir, "-tag", "v0.1.1"}
	assert.Equal(t, 1, run(context.Background(), args, &stdout, &stderr))
	assert.Equal(t, "kind=patch\nprevious=v0.1.0\n", stdout.String())
	assert.Contains(t, stderr.String(), "FAIL a patch release may only add expand migrations")

	stdout.Reset()
	stderr.Reset()
	assert.Equal(t, 0, run(context.Background(), []string{"-dir", repo.Dir, "-migrations", migrationsDir, "-tag", "v0.1.0"}, &stdout, &stderr))
	assert.Equal(t, "kind=initial\nprevious=\n", stdout.String())
	assert.Contains(t, stderr.String(), "passes every gate")

	assert.Equal(t, 2, run(context.Background(), []string{"-tag", "main"}, &stdout, &stderr))
	assert.Equal(t, 2, run(context.Background(), []string{"-nope"}, &stdout, &stderr))
	assert.Equal(t, 1, run(context.Background(), []string{"-dir", repo.Dir, "-tag", "v9.9.9"}, &stdout, &stderr))
}
