package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/backup"
)

const pruneVersion = "1.0.0"

func pruneFixture(t *testing.T, stamps ...string) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	var names []string
	for _, s := range stamps {
		name := backupFileName(pruneVersion, s)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600))
		names = append(names, name)
	}
	return dir, names
}

func present(t *testing.T, dir string) []string {
	t.Helper()
	files, err := listBackupFiles(dir)
	require.NoError(t, err)
	var out []string
	for _, f := range files {
		out = append(out, f.name)
	}
	return out
}

func verifyUnless(bad ...string) verifyFunc {
	return func(path string) error {
		for _, b := range bad {
			if filepath.Base(path) == b {
				return backup.ErrCorrupt
			}
		}
		return nil
	}
}

func pruneHost() (backupHost, *bytes.Buffer) {
	var out bytes.Buffer
	return backupHost{Out: &out, Now: time.Now}, &out
}

func TestPruneKeepsTheNewestGoodBackupsAndRemovesTheRest(t *testing.T) {
	dir, names := pruneFixture(t, "20261201T030000Z", "20261202T030000Z", "20261203T030000Z", "20261204T030000Z")
	host, out := pruneHost()
	require.NoError(t, pruneBackups(t.Context(), host, dir, 2, names[3], verifyUnless()))
	assert.Equal(t, []string{names[3], names[2]}, present(t, dir))
	assert.Contains(t, out.String(), "Removed old backup: "+names[0])
	assert.Contains(t, out.String(), "Removed old backup: "+names[1])
}

func TestPruneKeepsEverythingWhenThereAreFewerThanTheLimit(t *testing.T) {
	dir, names := pruneFixture(t, "20261203T030000Z", "20261204T030000Z")
	host, _ := pruneHost()
	require.NoError(t, pruneBackups(t.Context(), host, dir, 7, names[1], verifyUnless()))
	assert.Len(t, present(t, dir), 2)
}

func TestPruneNeverCountsOrDeletesAFileThatDoesNotVerify(t *testing.T) {
	dir, names := pruneFixture(t, "20261201T030000Z", "20261202T030000Z", "20261203T030000Z", "20261204T030000Z")
	host, out := pruneHost()
	require.NoError(t, pruneBackups(t.Context(), host, dir, 1, names[3], verifyUnless(names[1], names[0])))
	assert.ElementsMatch(t, []string{names[0], names[1], names[3]}, present(t, dir), "the damaged files stay for the operator, and the good surplus one goes")
	assert.Contains(t, out.String(), "Kept "+names[1]+": it did not verify (BACKUP_CORRUPT)")
}

func TestPruneKeepsAGoodOlderBackupWhenTheNewerOnesAreDamaged(t *testing.T) {
	dir, names := pruneFixture(t, "20261201T030000Z", "20261202T030000Z", "20261203T030000Z", "20261204T030000Z")
	host, _ := pruneHost()
	require.NoError(t, pruneBackups(t.Context(), host, dir, 1, names[3], verifyUnless(names[2], names[1])))
	assert.ElementsMatch(t, []string{names[1], names[2], names[3]}, present(t, dir), "the new one is the good one that stays, so the oldest good one goes")
}

func TestPruneRemovesNothingWhenTheNewBackupDoesNotVerify(t *testing.T) {
	dir, names := pruneFixture(t, "20261201T030000Z", "20261202T030000Z", "20261203T030000Z")
	host, _ := pruneHost()
	err := pruneBackups(t.Context(), host, dir, 1, names[2], verifyUnless(names[2]))
	require.ErrorIs(t, err, errNewBackupBad)
	require.ErrorIs(t, err, backup.ErrCorrupt)
	assert.Len(t, present(t, dir), 3)
	assert.Equal(t, 83, asBackupError(err).(*backupError).ExitCode()) //nolint:errcheck,forcetypeassert // The test asserts the type.
}

func TestPruneNeverRemovesTheBackupJustWrittenEvenWithAnOddClock(t *testing.T) {
	dir, names := pruneFixture(t, "20271201T030000Z", "20271202T030000Z", "20261203T030000Z")
	host, _ := pruneHost()
	require.NoError(t, pruneBackups(t.Context(), host, dir, 1, names[2], verifyUnless()))
	assert.Contains(t, present(t, dir), names[2])
}

func TestPruneOnlyTouchesFilesThatMatchTheBackupName(t *testing.T) {
	dir, names := pruneFixture(t, "20261201T030000Z", "20261202T030000Z", "20261203T030000Z")
	outside := filepath.Join(t.TempDir(), "precious")
	require.NoError(t, os.WriteFile(outside, []byte("do not delete"), 0o600))
	decoys := map[string]func(path string) error{
		"notes.txt": func(p string) error { return os.WriteFile(p, []byte("x"), 0o600) },
		"dhow-backup-1.0.0-20261201T030000Z.dhowbak.partial": func(p string) error { return os.WriteFile(p, []byte("x"), 0o600) },
		"dhow-backup-1.0.0-20250101T030000Z.dhowbak":         func(p string) error { return os.Symlink(outside, p) },
		"dhow-backup-1.0.0-20250102T030000Z.dhowbak":         func(p string) error { return os.Mkdir(p, 0o700) },
		"other-backup-1.0.0-20250103T030000Z.dhowbak":        func(p string) error { return os.WriteFile(p, []byte("x"), 0o600) },
		".staging-123": func(p string) error { return os.Mkdir(p, 0o700) },
	}
	for name, build := range decoys {
		require.NoError(t, build(filepath.Join(dir, name)))
	}
	host, _ := pruneHost()
	require.NoError(t, pruneBackups(t.Context(), host, dir, 1, names[2], verifyUnless()))
	for name := range decoys {
		_, err := os.Lstat(filepath.Join(dir, name))
		require.NoError(t, err, "%s must stay", name)
	}
	data, err := os.ReadFile(outside)
	require.NoError(t, err)
	assert.Equal(t, "do not delete", string(data))
	assert.Equal(t, []string{names[2]}, present(t, dir))
}

func TestPruneStopsWhenTheContextIsCancelled(t *testing.T) {
	dir, names := pruneFixture(t, "20261201T030000Z", "20261202T030000Z", "20261203T030000Z")
	host, _ := pruneHost()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	called := 0
	verify := func(string) error {
		called++
		return nil
	}
	err := pruneBackups(ctx, host, dir, 1, names[2], verify)
	require.ErrorIs(t, err, errPruneFailed)
	assert.Len(t, present(t, dir), 3)
	assert.Equal(t, 1, called, "only the new backup was checked")
}

func TestRequireWithinLimit(t *testing.T) {
	require.NoError(t, requireWithinLimit(0, 1<<40), "no limit set")
	require.NoError(t, requireWithinLimit(100, 100))
	err := requireWithinLimit(100, 101)
	require.ErrorIs(t, err, errTooLarge)
	assert.Contains(t, err.Error(), config.EnvBackupMaxBytes)
	assert.Equal(t, exitTooLarge, asBackupError(err).(*backupError).ExitCode()) //nolint:errcheck,forcetypeassert // The test asserts the type.
	assert.NotEqual(t, exitNoSpace, exitTooLarge, "the limit and the free space are different errors")
}

func TestPruneFailureHasItsOwnExitCode(t *testing.T) {
	err := asBackupError(errors.Join(errPruneFailed, errors.New("remove x: permission denied")))
	assert.Equal(t, exitPrune, err.(*backupError).ExitCode()) //nolint:errcheck,forcetypeassert // The test asserts the type.
}

func TestCreateRefusesAnOverLimitBackupBeforeWritingAnything(t *testing.T) {
	e := newBackupEnv(t)
	e.extraEnv = map[string]string{config.EnvBackupMaxBytes: "1"}
	_, err := e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile, "--pg-dump", e.pgDump)
	require.ErrorIs(t, err, errTooLarge)
	assert.Equal(t, exitTooLarge, exitCode(err))
	_, statErr := os.Stat(e.outDir)
	assert.ErrorIs(t, statErr, os.ErrNotExist, "no directory and no file were made")
}

func TestCreateRefusesAWrongLimitBeforeAnythingElse(t *testing.T) {
	e := newBackupEnv(t)
	e.extraEnv = map[string]string{config.EnvBackupKeep: "0"}
	_, err := e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile, "--pg-dump", e.pgDump)
	require.Error(t, err)
	assert.Contains(t, err.Error(), config.EnvBackupKeep)
	_, statErr := os.Stat(e.outDir)
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestCreateWithKeepRemovesTheOldestAfterVerifying(t *testing.T) {
	e := newBackupEnv(t)
	e.extraEnv = map[string]string{config.EnvBackupKeep: "2"}
	var created []string
	for i := range 3 {
		e.now = e.now.Add(time.Duration(i+1) * time.Hour)
		created = append(created, filepath.Base(e.create()))
	}
	assert.Equal(t, []string{created[2], created[1]}, present(t, e.outDir))
	assert.Contains(t, e.out.String(), "Removed old backup: "+created[0])
	for _, name := range created[1:] {
		out, err := e.run("verify", filepath.Join(e.outDir, name), "--key-file", e.keyFile)
		require.NoError(t, err, out)
	}
}

func TestCreateKeepsABackupMadeWithAnotherKey(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	otherKey := filepath.Join(t.TempDir(), "other-key")
	require.NoError(t, os.WriteFile(otherKey, []byte(randomHex(t, backup.KeySize)+"\n"), 0o600))
	e.now = e.now.Add(time.Hour)
	_, err := e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", otherKey, "--pg-dump", e.pgDump)
	require.NoError(t, err)
	e.extraEnv = map[string]string{config.EnvBackupKeep: "1"}
	e.now = e.now.Add(time.Hour)
	_, err = e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", otherKey, "--pg-dump", e.pgDump)
	require.NoError(t, err)
	assert.Len(t, present(t, e.outDir), 2, "the first backup does not open with this key, so it is left alone, and one good backup is kept")
	assert.Contains(t, e.out.String(), "BACKUP_WRONG_KEY")
}

func TestCreateRefusesAnOutputDirectoryOthersCanOpen(t *testing.T) {
	e := newBackupEnv(t)
	require.NoError(t, os.MkdirAll(e.outDir, 0o755)) //nolint:gosec // The test needs a directory that is too open.
	require.NoError(t, os.Chmod(e.outDir, 0o755))    //nolint:gosec // The test needs a directory that is too open.
	_, err := e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile, "--pg-dump", e.pgDump)
	require.ErrorIs(t, err, errWorkDir)
	entries, readErr := os.ReadDir(e.outDir)
	require.NoError(t, readErr)
	assert.Empty(t, entries, "nothing was written into the open directory")
}
