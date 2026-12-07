package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migrate "github.com/Khaymah/dhow/apps/cli/internal/Migrate"
)

func writeSpec(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func TestMigrateCheckOnACurrentFileSaysNotNeededAndExitsZero(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			out, errOut, code := run([]string{"migrate", "--check", "--lang", lang, "testdata/valid.dhow.yml"}, nil)
			assert.Equal(t, ExitValid, code)
			assert.Empty(t, errOut)
			if lang == "en" {
				assert.Contains(t, out, "No migration is needed")
			} else {
				assert.Contains(t, out, "لا حاجة إلى انتقال")
			}
		})
	}
}

func TestMigrateWithoutOptionsBehavesLikeCheck(t *testing.T) {
	_, _, code := run([]string{"migrate", "testdata/valid.dhow.yml"}, nil)
	assert.Equal(t, ExitValid, code)
}

func TestMigrateUsageAndFileErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.yml")
	cases := []struct {
		name string
		args []string
		code int
		err  string
	}{
		{"unknown option", []string{"migrate", "--force"}, ExitUsage, "--force is not an option"},
		{"two paths", []string{"migrate", "a.yml", "b.yml"}, ExitUsage, "give one path only"},
		{"bad language", []string{"migrate", "--lang", "fr"}, ExitUsage, "--lang is en or ar"},
		{"language without a value", []string{"migrate", "--lang"}, ExitUsage, "--lang needs a value"},
		{"missing file", []string{"migrate", "--check", missing}, ExitUsage, "the file does not exist"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, errOut, code := run(tc.args, nil)
			assert.Equal(t, tc.code, code)
			assert.Contains(t, errOut, tc.err)
		})
	}
}

func TestMigrateAgainstAWindowWithAVersionTwo(t *testing.T) {
	window := migrate.Window{Current: 2, Oldest: 1}
	oldFile := writeSpec(t, "old.yml", "version: 1\non:\n  push: {}\njobs:\n  build:\n    steps:\n      - run: make\n")
	newerFile := writeSpec(t, "newer.yml", "version: 3\non:\n  push: {}\njobs:\n  build:\n    steps:\n      - run: make\n")
	broken := writeSpec(t, "broken.yml", "version: [\n")
	cases := []struct {
		name    string
		args    []string
		code    int
		out     string
		errText string
	}{
		{"an old file needs migration", []string{"--check", oldFile}, ExitInvalid, "will stop working in a coming release", ""},
		{"write has nothing to write to yet", []string{"--write", oldFile}, ExitUsage, "", "nothing was written"},
		{"a newer file is not supported", []string{"--check", newerFile}, ExitInvalid, "not supported by this dhow", ""},
		{"a broken file points to lint", []string{"--check", broken}, ExitInvalid, "Run dhow lint", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := runMigrateWindow(append([]string{"--lang", "en"}, tc.args...), Env{Out: &out, Err: &errOut}, window)
			assert.Equal(t, tc.code, code)
			assert.Contains(t, out.String(), tc.out)
			assert.Contains(t, errOut.String(), tc.errText)
		})
	}
}

func TestMigrateNeverWritesTheFile(t *testing.T) {
	path := writeSpec(t, "keep.yml", "version: 1\non:\n  push: {}\njobs:\n  build:\n    steps:\n      - run: make\n")
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	for _, args := range [][]string{{"migrate", "--check", path}, {"migrate", "--write", path}} {
		run(args, nil)
	}
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}
