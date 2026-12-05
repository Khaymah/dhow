package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheSweepRemovesOnlyOldUnfinishedBackupFilesOfThisTool(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	write := func(name string, age time.Duration) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
		require.NoError(t, os.Chtimes(path, now.Add(-age), now.Add(-age)))
		return path
	}
	oldPartial := write("dhow-backup-1.4.0-20261203T093015Z.dhowbak.partial", 48*time.Hour)
	freshPartial := write("dhow-backup-1.4.0-20261203T093016Z.dhowbak.partial", time.Hour)
	oldBackup := write("dhow-backup-1.4.0-20261203T093017Z.dhowbak", 48*time.Hour)
	foreign := write("notes.dhowbak.partial", 48*time.Hour)
	odd := write("dhow-backup-a b-20261203T093015Z.dhowbak.partial", 48*time.Hour)
	target := filepath.Join(t.TempDir(), "precious")
	require.NoError(t, os.WriteFile(target, []byte("keep"), 0o600))
	link := filepath.Join(dir, "dhow-backup-1.4.0-20261203T093018Z.dhowbak.partial")
	require.NoError(t, os.Symlink(target, link))
	aDirectory := filepath.Join(dir, "dhow-backup-1.4.0-20261203T093019Z.dhowbak.partial")
	require.NoError(t, os.Mkdir(aDirectory, 0o700))
	require.NoError(t, os.Chtimes(aDirectory, now.Add(-48*time.Hour), now.Add(-48*time.Hour)))

	var out bytes.Buffer
	host := backupHost{Out: &out, Now: func() time.Time { return now.Add(time.Hour) }}
	require.NoError(t, sweepStaging(host, dir))

	assert.NoFileExists(t, oldPartial)
	assert.Contains(t, out.String(), "Removed an old unfinished file: dhow-backup-1.4.0-20261203T093015Z.dhowbak.partial")
	for _, kept := range []string{freshPartial, oldBackup, foreign, odd, target} {
		assert.FileExists(t, kept)
	}
	assert.DirExists(t, aDirectory)
	_, err := os.Lstat(link)
	require.NoError(t, err, "a link is left alone")

	host.Now = func() time.Time { return now.Add(72 * time.Hour) }
	require.NoError(t, sweepStaging(host, dir))
	_, err = os.Lstat(link)
	require.NoError(t, err, "a link is never removed, however old")
	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(data))
	assert.FileExists(t, oldBackup, "a finished backup is never swept")
	assert.NoFileExists(t, freshPartial, "it is old by then")
	assert.DirExists(t, aDirectory, "a directory with that name is not a partial file")
}
