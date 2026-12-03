package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	"github.com/Khaymah/dhow/internal/backup"
)

func (e *backupEnv) tables(dbURL string) int64 {
	e.t.Helper()
	n, _, err := countUserTables(e.t.Context(), e.pool(dbURL))
	require.NoError(e.t, err)
	return n
}

func (e *backupEnv) marker(dbURL string) string {
	e.t.Helper()
	var note string
	require.NoError(e.t, e.pool(dbURL).QueryRow(e.t.Context(), `SELECT "Note" FROM "BackupMarker"`).Scan(&note))
	return note
}

func TestRestoreBringsBackTheDatabaseTheKeyringAndTheSecretKey(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	require.Zero(t, e.tables(e.dstURL))

	e.dbURL = e.dstURL
	target := filepath.Join(t.TempDir(), "restored")
	out, err := e.run(e.restoreArgs(file, "--config-target", target)...)
	require.NoError(t, err, out)
	assert.Contains(t, out, "Restored the database "+e.dstName)

	assert.Equal(t, markerText, e.marker(e.dstURL))
	assert.Equal(t, e.tables(e.srcURL), e.tables(e.dstURL))
	env, err := os.ReadFile(filepath.Join(target, "c0", "dhow.env"))
	require.NoError(t, err)
	assert.Equal(t, "DHOW_SECRET_KEY="+e.secretKey+"\n", string(env))
	info, err := os.Stat(filepath.Join(target, "c0", "credentials", "dhow-keyring"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	ringDir, err := os.Stat(filepath.Join(target, "c0", "credentials"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), ringDir.Mode().Perm())

	ring, err := keys.ReadKeyringFile(filepath.Join(target, "c0", "credentials", "dhow-keyring"), keys.FileRules{})
	require.NoError(t, err)
	provider, err := keys.NewFileProvider(ring)
	require.NoError(t, err)
	manager := keys.NewManager(e.pool(e.dstURL), provider, slog.New(slog.DiscardHandler))
	opened, err := manager.Envelope().Open(t.Context(), keys.InstanceOwner(), sealLabel, []byte("row"), e.sealed)
	require.NoError(t, err)
	assert.Equal(t, sealedText, string(opened), "a secret sealed before the backup opens after the restore")
	require.NoError(t, manager.Verify(t.Context()))
	assert.NotContains(t, out, e.secretKey)
}

func TestRestoreRefusesADatabaseThatHoldsData(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	target := filepath.Join(t.TempDir(), "restored")
	tests := []struct {
		name  string
		extra []string
	}{
		{"no flags", nil},
		{"force alone", []string{"--force"}},
		{"a confirmation alone", []string{"--confirm", "replace-" + e.srcName}},
		{"force with another database name", []string{"--force", "--confirm", "replace-other"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := e.tables(e.srcURL)
			_, err := e.run(e.restoreArgs(file, append([]string{"--config-target", target}, tt.extra...)...)...)
			require.ErrorIs(t, err, errRestoreRefused)
			assert.Equal(t, exitRestoreRefused, exitCode(err))
			assert.Contains(t, err.Error(), "--confirm replace-"+e.srcName)
			assert.Equal(t, before, e.tables(e.srcURL))
			assert.NoDirExists(t, target, "no file is written when the database is refused")
		})
	}
	_, err := e.pool(e.srcURL).Exec(t.Context(), `UPDATE "BackupMarker" SET "Note" = 'changed after the backup'`)
	require.NoError(t, err)
	out, err := e.run(e.restoreArgs(file, "--config-target", target, "--force", "--confirm", "replace-"+e.srcName)...)
	require.NoError(t, err, out)
	assert.Equal(t, markerText, e.marker(e.srcURL), "a confirmed restore puts the backed up data back")
}

func TestRestoreNeverWritesOverExistingConfigFilesWithoutForceAndConfirmation(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	e.dbURL = e.dstURL
	_, err := e.run(e.restoreArgs(file, "--in-place")...)
	require.ErrorIs(t, err, errConfigExists)
	assert.Zero(t, e.tables(e.dstURL), "the database is untouched when a file would be replaced")

	original, err := os.ReadFile(filepath.Join(e.cfgDir, "dhow.env"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(e.cfgDir, "dhow.env"), []byte("changed\n"), 0o600))
	require.NoError(t, os.Chmod(filepath.Join(e.cfgDir, "credentials"), 0o755))
	_, err = e.run(e.restoreArgs(file, "--in-place", "--force")...)
	require.ErrorIs(t, err, errRestoreRefused, "force alone is not enough to overwrite config files")
	assert.Zero(t, e.tables(e.dstURL))
	kept, err := os.ReadFile(filepath.Join(e.cfgDir, "dhow.env"))
	require.NoError(t, err)
	assert.Equal(t, "changed\n", string(kept))
	dirInfo, err := os.Stat(filepath.Join(e.cfgDir, "credentials"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), dirInfo.Mode().Perm(), "an existing directory keeps its mode")

	out, err := e.run(e.restoreArgs(file, "--in-place", "--force", "--confirm", "replace-"+e.dstName)...)
	require.NoError(t, err, out)
	assert.Contains(t, out, "Config files go to: "+e.cfgDir)
	assert.Contains(t, out, "Replaces: "+filepath.Join(e.cfgDir, "dhow.env"))
	env, err := os.ReadFile(filepath.Join(e.cfgDir, "dhow.env"))
	require.NoError(t, err)
	assert.Equal(t, string(original), string(env))
	left, err := filepath.Glob(filepath.Join(e.cfgDir, "*"+restoreTempName+"*"))
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestRestoreNeedsToKnowWhereTheConfigGoes(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	e.dbURL = e.dstURL
	_, err := e.run(e.restoreArgs(file)...)
	require.ErrorIs(t, err, errConfigWhere)
	assert.Equal(t, exitRestoreRefused, exitCode(err))
	_, err = e.run(e.restoreArgs(file, "--in-place", "--config-target", t.TempDir())...)
	require.ErrorIs(t, err, errConfigWhere)
	_, err = e.run(e.restoreArgs(file, "--in-place")...)
	require.ErrorIs(t, err, errConfigExists)
	assert.Zero(t, e.tables(e.dstURL))
}

func craftBackup(t *testing.T, e *backupEnv, ring *keys.Keyring, checks []backup.KekCheck) string {
	t.Helper()
	return forgeBackup(t, e, ring, checks, []byte("not a real dump; the restore must stop before it reads this"), func(*backup.Manifest) {})
}

func forgeBackup(t *testing.T, e *backupEnv, ring *keys.Keyring, checks []backup.KekCheck, dump []byte, mutate func(m *backup.Manifest)) string {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "etc", "dhow")
	require.NoError(t, os.MkdirAll(filepath.Join(cfg, "credentials"), 0o700))
	ringPath := filepath.Join(cfg, "credentials", "dhow-keyring")
	require.NoError(t, keys.CreateKeyringFile(ringPath, ring))
	roots, err := resolveConfigRoots([]string{cfg})
	require.NoError(t, err)
	entries, _, err := scanConfig(roots)
	require.NoError(t, err)
	var tarball bytes.Buffer
	require.NoError(t, writeConfigTar(&tarball, entries))
	entry, ok := entryNameFor(roots, ringPath)
	require.True(t, ok)
	m := backup.Manifest{
		FormatVersion: backup.FormatVersion, DhowVersion: "1.0.0", SchemaVersion: 52, SchemaFloor: "0.0.0", CreatedAt: e.host().Now(),
		Keyring: checks, KeyringEntry: entry, ConfigRoots: roots,
		Parts: []backup.Part{partFor(t, backup.PartDatabase, backup.KindDatabase, dump), partFor(t, backup.PartConfig, backup.KindConfig, tarball.Bytes())},
	}
	mutate(&m)
	encoded, err := json.Marshal(m)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "dhow-backup-1.0.0-20261203T093015Z.dhowbak")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	require.NoError(t, err)
	w, err := backup.NewWriter(f, e.keyBytes)
	require.NoError(t, err)
	_, err = w.Write(binary.BigEndian.AppendUint32(nil, uint32(len(encoded))))
	require.NoError(t, err)
	_, err = w.Write(encoded)
	require.NoError(t, err)
	for _, p := range m.Parts {
		data := dump
		if p.Name == backup.PartConfig {
			data = tarball.Bytes()
		}
		_, err = w.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, f.Close())
	return path
}

func partFor(t *testing.T, name, kind string, data []byte) backup.Part {
	t.Helper()
	part, err := backup.DescribeFile(func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }, name, kind)
	require.NoError(t, err)
	return part
}

func checkOf(t *testing.T, ring *keys.Keyring, version int32, state string) backup.KekCheck {
	t.Helper()
	provider, err := keys.NewFileProvider(ring)
	require.NoError(t, err)
	value, err := provider.CheckValue(t.Context(), version)
	require.NoError(t, err)
	return backup.KekCheck{Version: version, State: state, CheckValue: hex.EncodeToString(value)}
}

func TestRestoreStopsOnAKeyringThatIsNotOfTheDatabase(t *testing.T) {
	e := newBackupEnv(t)
	e.dbURL = e.dstURL
	inBackup, err := keys.GenerateKeyring(1)
	require.NoError(t, err)
	ofTheDatabase, err := keys.GenerateKeyring(1)
	require.NoError(t, err)
	missing, err := keys.GenerateKeyring(1)
	require.NoError(t, err)
	tests := []struct {
		name   string
		checks []backup.KekCheck
		code   string
	}{
		{"another key for the same version", []backup.KekCheck{checkOf(t, ofTheDatabase, 1, keys.KekActive)}, keys.CodeKeyringMismatch},
		{"an active version the keyring does not hold", []backup.KekCheck{
			checkOf(t, inBackup, 1, keys.KekRetiring), {Version: 2, State: keys.KekActive, CheckValue: checkOf(t, missing, 1, "").CheckValue},
		}, keys.CodeKeyringMissingVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := craftBackup(t, e, inBackup, tt.checks)
			target := filepath.Join(t.TempDir(), "restored")
			_, err := e.run(e.restoreArgs(file, "--config-target", target)...)
			var ke *keys.Error
			require.ErrorAs(t, err, &ke)
			assert.Equal(t, tt.code, ke.Code)
			assert.Equal(t, keys.ExitKeyring, exitCode(err))
			assert.Zero(t, e.tables(e.dstURL), "the database is untouched")
			assert.NoDirExists(t, target)
			_, err = e.run("verify", file, "--key-file", e.keyFile)
			require.ErrorAs(t, err, &ke, "verify finds the same defect")
		})
	}
}

func TestADamagedBackupNeverReachesTheDatabase(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	raw[backup.HeaderSize+40] ^= 0x01
	damaged := filepath.Join(t.TempDir(), "damaged.dhowbak")
	require.NoError(t, os.WriteFile(damaged, raw, 0o600))
	e.dbURL = e.dstURL
	_, err = e.run(e.restoreArgs(damaged, "--config-target", filepath.Join(t.TempDir(), "r"))...)
	require.ErrorIs(t, err, backup.ErrCorrupt)
	assert.Equal(t, 83, exitCode(err))
	assert.Zero(t, e.tables(e.dstURL))
	staging, err := filepath.Glob(filepath.Join(e.workDir, stagingPrefix+"*"))
	require.NoError(t, err)
	assert.Empty(t, staging, "the staged parts are removed")
	nextToFile, err := filepath.Glob(filepath.Join(filepath.Dir(damaged), stagingPrefix+"*"))
	require.NoError(t, err)
	assert.Empty(t, nextToFile, "nothing is staged next to the backup file")
}

func TestRestoreStopsWhenThereIsNotRoomToStage(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	e.dbURL = e.dstURL
	e.freeBytes = func(string) (uint64, error) { return 10, nil }
	_, err := e.run(e.restoreArgs(file)...)
	require.ErrorIs(t, err, errNoSpace)
	assert.Zero(t, e.tables(e.dstURL))
	assert.NoDirExists(t, e.workDir, "no staging directory was made")
}
