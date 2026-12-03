package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	"github.com/Khaymah/dhow/internal/backup"
)

const minNeedleBytes = 16

func TestParseBackupArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want backupOptions
		ok   bool
	}{
		{
			"create with every flag",
			[]string{"create", "--out", "/b", "--config", "/etc/dhow", "--config", "/srv/.env", "--key-file", "/k", "--pg-dump", "pg_dump"},
			backupOptions{Command: "create", Out: "/b", Config: []string{"/etc/dhow", "/srv/.env"}, KeyFile: "/k", PgTool: "pg_dump"},
			true,
		},
		{"list", []string{"list", "--out", "/b"}, backupOptions{Command: "list", Out: "/b"}, true},
		{"verify with the file first", []string{"verify", "/b/x.dhowbak", "--key-file", "/k"}, backupOptions{Command: "verify", File: "/b/x.dhowbak", KeyFile: "/k"}, true},
		{"verify with the file last", []string{"verify", "--key-file", "/k", "/b/x.dhowbak"}, backupOptions{Command: "verify", File: "/b/x.dhowbak", KeyFile: "/k"}, true},
		{
			"restore with the confirmation",
			[]string{"restore", "/b/x.dhowbak", "--force", "--confirm", "replace-dhow"},
			backupOptions{Command: "restore", File: "/b/x.dhowbak", Force: true, Confirm: "replace-dhow"},
			true,
		},
		{"nothing", nil, backupOptions{}, false},
		{"unknown command", []string{"prune"}, backupOptions{}, false},
		{"verify without a file", []string{"verify"}, backupOptions{}, false},
		{"verify with two files", []string{"verify", "a", "b"}, backupOptions{}, false},
		{"list with a file", []string{"list", "a"}, backupOptions{}, false},
		{"create with a restore flag", []string{"create", "--force"}, backupOptions{}, false},
		{"restore with another command flag", []string{"restore", "a", "--out", "/x"}, backupOptions{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseBackupArgs(tt.args)
			if !tt.ok {
				require.ErrorIs(t, err, errBackupUsage)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBackupIsADispatchedCommand(t *testing.T) {
	err := run(t.Context(), []string{"backup"})
	require.ErrorIs(t, err, errBackupUsage)
	assert.Equal(t, 1, exitCode(err))
}

func TestCreateVerifyAndKeepEverythingPrivate(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	assert.Regexp(t, `dhow-backup-[A-Za-z0-9._-]+-20261203T093015Z\.dhowbak$`, file)
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	dirInfo, err := os.Stat(e.outDir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
	left, err := os.ReadDir(e.outDir)
	require.NoError(t, err)
	assert.Len(t, left, 1, "the staging directory and the partial file are gone")

	out, err := e.run("verify", file, "--key-file", e.keyFile)
	require.NoError(t, err)
	assert.Contains(t, out, "Backup is intact")
	assert.Contains(t, out, "Part database.pgdump")
	assert.Contains(t, out, "Part config.tar")

	listed, err := e.run("list", "--out", e.outDir)
	require.NoError(t, err)
	assert.Contains(t, listed, filepath.Base(file))
	assert.Contains(t, listed, "1 backups")
}

func TestListWithNoDirectory(t *testing.T) {
	e := newBackupEnv(t)
	out, err := e.run("list", "--out", filepath.Join(t.TempDir(), "none"))
	require.NoError(t, err)
	assert.Contains(t, out, "No backups in")
}

func TestTheBackupFileHoldsNoSecretInClear(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	ringText, err := os.ReadFile(e.keyringPath)
	require.NoError(t, err)
	needles := map[string]string{
		"the secret key": e.secretKey, "the database password": e.password, "a sealed secret before it was sealed": sealedText,
		"a row of the database": markerText, "the table of the marker": "BackupMarker", "the pg_dump header": "PGDMP",
		"the config file name": "dhow.env", "the name of the keyring": "dhow-keyring",
	}
	for _, f := range strings.Fields(string(ringText)) {
		if len(f) >= minNeedleBytes {
			needles["a keyring token "+f[:4]] = f
		}
	}
	for what, needle := range needles {
		assert.False(t, bytes.Contains(raw, []byte(needle)), "the backup file holds %s in clear", what)
	}

	var database, configTar []byte
	_, err = backup.Read(bytes.NewReader(raw), e.keyBytes, func(_ backup.Manifest, p backup.Part, r io.Reader) error {
		data, err := io.ReadAll(r)
		if p.Name == backup.PartDatabase {
			database = data
		} else {
			configTar = data
		}
		return err
	})
	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(database, []byte("PGDMP")), "the part is a real dump, so the search above proves something")
	assert.True(t, bytes.Contains(database, []byte("BackupMarker")))
	assert.True(t, bytes.Contains(configTar, []byte(e.secretKey)))
	assert.True(t, bytes.Contains(configTar, bytes.TrimSpace(ringText)))
}

func TestNoCommandOutputHoldsASecret(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	var all strings.Builder
	all.WriteString(e.out.String())
	out, err := e.run("verify", file, "--key-file", e.keyFile)
	require.NoError(t, err)
	all.WriteString(out)
	_, err = e.run("verify", file, "--key-file", e.keyFile+"-missing")
	require.Error(t, err)
	all.WriteString(err.Error())
	e.freeBytes = func(string) (uint64, error) { return 1, nil }
	_, err = e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile)
	require.Error(t, err)
	all.WriteString(err.Error())
	e.dbURL = e.srcURL + "&application_name=x"
	_, err = e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile, "--pg-dump", "/definitely/not/here")
	require.Error(t, err)
	all.WriteString(err.Error())
	for _, secret := range []string{e.secretKey, e.password, hex32(e.keyBytes)} {
		assert.NotContains(t, all.String(), secret)
	}
}

func TestNotEnoughSpaceStopsBeforeAnythingIsWritten(t *testing.T) {
	e := newBackupEnv(t)
	var asked string
	e.freeBytes = func(path string) (uint64, error) {
		asked = path
		return 1024, nil
	}
	_, err := e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile, "--pg-dump", "/definitely/not/here")
	require.ErrorIs(t, err, errNoSpace)
	assert.Equal(t, exitNoSpace, exitCode(err))
	assert.Equal(t, e.outDir, asked)
	assert.NoDirExists(t, e.outDir, "the directory is not even created")
	assert.NoDirExists(t, filepath.Dir(e.outDir))
}

func TestCreateRefusesAKeyringThatIsNotOfTheDatabase(t *testing.T) {
	e := newBackupEnv(t)
	other, err := keys.GenerateKeyring(1)
	require.NoError(t, err)
	require.NoError(t, os.Remove(e.keyringPath))
	require.NoError(t, keys.CreateKeyringFile(e.keyringPath, other))
	_, err = e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile, "--pg-dump", e.pgDump)
	var ke *keys.Error
	require.ErrorAs(t, err, &ke)
	assert.Equal(t, keys.CodeKeyringMismatch, ke.Code)
	assert.Equal(t, keys.ExitKeyring, exitCode(err))
	assert.NoDirExists(t, e.outDir)
}

func TestCreateNeedsTheKeyringInsideAConfigPath(t *testing.T) {
	e := newBackupEnv(t)
	other := filepath.Join(t.TempDir(), "x", "other")
	require.NoError(t, os.MkdirAll(other, 0o700))
	_, err := e.run("create", "--out", e.outDir, "--config", other, "--key-file", e.keyFile)
	require.ErrorIs(t, err, errKeyringOutside)
}

func TestCreateRefusesBadConfigPaths(t *testing.T) {
	e := newBackupEnv(t)
	link := filepath.Join(filepath.Dir(e.cfgDir), "link")
	require.NoError(t, os.Symlink(e.keyringPath, link))
	tests := []struct {
		name string
		path string
	}{
		{"the root of the disk", "/"},
		{"one directory below the root", "/etc"},
		{"a missing path", filepath.Join(t.TempDir(), "a", "missing")},
		{"a symbolic link", link},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := e.run("create", "--out", e.outDir, "--config", tt.path, "--key-file", e.keyFile)
			require.ErrorIs(t, err, errConfigPath)
		})
	}
	nested := filepath.Join(e.cfgDir, "credentials")
	_, err := e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--config", nested, "--key-file", e.keyFile)
	require.ErrorIs(t, err, errConfigPath)
	require.NoError(t, os.Symlink(e.keyringPath, filepath.Join(e.cfgDir, "inner-link")))
	_, err = e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile)
	require.ErrorIs(t, err, errConfigEntry)
	assert.NoDirExists(t, e.outDir)
}

func TestTheBackupKeyIsRequiredAndChecked(t *testing.T) {
	e := newBackupEnv(t)
	_, err := e.run("create", "--out", e.outDir, "--config", e.cfgDir)
	require.ErrorIs(t, err, errKeyRequired)
	open := filepath.Join(t.TempDir(), "open-key")
	require.NoError(t, os.WriteFile(open, []byte(hex32(e.keyBytes)), 0o644))
	require.NoError(t, os.Chmod(open, 0o644))
	_, err = e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", open)
	require.ErrorIs(t, err, backup.ErrKeyFile)
	assert.Equal(t, 90, exitCode(err))
}
