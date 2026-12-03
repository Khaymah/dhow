package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
	"github.com/Khaymah/dhow/internal/backup"
)

const (
	extraMigration    = "99001_dryrun_extra.sql"
	exitWrongKey      = 82
	exitCorruptBackup = 83
	tempDatabaseLike  = tempDatabasePrefix + "%"
)

func TestParseAgainstBackup(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		handled bool
		want    dryRunOptions
		wantErr bool
	}{
		{"the plain dry run is left to the migrate command", []string{"dry-run", "--timeout", "30s"}, false, dryRunOptions{}, false},
		{"another migrate command", []string{"status"}, false, dryRunOptions{}, false},
		{"nothing", nil, false, dryRunOptions{}, false},
		{
			"every flag", []string{"dry-run", "--against-backup", "/b/x.dhowbak", "--key-file", "/k", "--work-dir", "/w", "--pg-restore", "pg_restore", "--admin-url-file", "/a", "--timeout", "2m"},
			true, dryRunOptions{File: "/b/x.dhowbak", KeyFile: "/k", WorkDir: "/w", PgTool: "pg_restore", AdminURLFile: "/a", Timeout: 2 * time.Minute}, false,
		},
		{"the equals form", []string{"dry-run", "--against-backup=/b/x.dhowbak"}, true, dryRunOptions{File: "/b/x.dhowbak", Timeout: dryRunApplyTimeout}, false},
		{"no file", []string{"dry-run", "--against-backup", ""}, true, dryRunOptions{}, true},
		{"an unknown flag", []string{"dry-run", "--against-backup", "/b", "--database", "x"}, true, dryRunOptions{}, true},
		{"a stray argument", []string{"dry-run", "--against-backup", "/b", "extra"}, true, dryRunOptions{}, true},
		{"a zero timeout", []string{"dry-run", "--against-backup", "/b", "--timeout", "0s"}, true, dryRunOptions{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, handled, err := parseAgainstBackup(tt.args)
			assert.Equal(t, tt.handled, handled)
			if tt.wantErr {
				require.ErrorIs(t, err, errDryRunUsage)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTheTemporaryDatabaseNameIsDerivedSafelyAndNeverTheLiveOne(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		name, err := tempDatabaseName()
		require.NoError(t, err)
		assert.Regexp(t, reTempDatabase, name)
		assert.False(t, seen[name], "names do not repeat")
		seen[name] = true
	}
	for _, raw := range []string{
		"postgres://dhow:pw@db.internal:5432/dhow?sslmode=require",
		"postgres://dhow:pw@/dhow?host=/var/run/postgresql&port=5432&sslmode=require",
	} {
		got, err := withDatabaseName(raw, "dhow_dryrun_0123456789abcdef")
		require.NoError(t, err)
		assert.Contains(t, got, "/dhow_dryrun_0123456789abcdef")
		assert.NotContains(t, got, "/dhow?", "the live name is gone")
		assert.Contains(t, got, "sslmode=require", "the other options stay")
	}
	_, err := withDatabaseName("mysql://x/y", "dhow_dryrun_0123456789abcdef")
	require.ErrorIs(t, err, errDatabaseDB)
	assert.NotRegexp(t, reTempDatabase, "dhow")
	assert.NotRegexp(t, reTempDatabase, `x"; DROP DATABASE dhow; --`)
}

func (e *backupEnv) tempDatabases() []string {
	e.t.Helper()
	rows, err := e.admin.Query(e.t.Context(), "SELECT datname FROM pg_database WHERE datname LIKE $1", tempDatabaseLike)
	require.NoError(e.t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(e.t, err)
	return names
}

func (e *backupEnv) dryRun(extra ...string) (string, error) {
	e.t.Helper()
	e.out.Reset()
	args := append([]string{"--against-backup", e.lastBackup(), "--key-file", e.keyFile, "--pg-restore", e.pgRestore, "--work-dir", e.workDir}, extra...)
	opts, handled, err := parseAgainstBackup(append([]string{"dry-run"}, args...))
	require.True(e.t, handled)
	require.NoError(e.t, err)
	opts.migrator = e.migrator
	return e.out.String(), asBackupError(migrateAgainstBackup(e.t.Context(), e.host(), opts))
}

func (e *backupEnv) lastBackup() string {
	e.t.Helper()
	files, err := filepath.Glob(filepath.Join(e.outDir, "*"+backupExtension))
	require.NoError(e.t, err)
	require.NotEmpty(e.t, files)
	return files[len(files)-1]
}

func (e *backupEnv) withExtraMigration(sql string) {
	e.t.Helper()
	fsys := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.FS, ".")
	require.NoError(e.t, err)
	for _, entry := range entries {
		data, readErr := fs.ReadFile(migrations.FS, entry.Name())
		require.NoError(e.t, readErr)
		fsys[entry.Name()] = &fstest.MapFile{Data: data}
	}
	fsys[extraMigration] = &fstest.MapFile{Data: []byte("-- dhow:phase expand\n-- +goose Up\n" + sql)}
	e.migrator = func(pool *pgxpool.Pool, bin migrations.Binary) (*migrations.Migrator, error) {
		return migrations.NewMigratorFS(pool, fsys, bin)
	}
}

func TestDryRunAgainstABackupAppliesThePendingMigrationsOnACopy(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	e.withExtraMigration("CREATE TABLE \"DryRunExtra\" (\"Id\" int);\n")
	before := e.countRows("BackupMarker")
	out, err := e.dryRun()
	require.NoError(t, err, out)
	assert.Contains(t, e.out.String(), "1 pending")
	assert.Contains(t, e.out.String(), extraMigration)
	assert.Contains(t, e.out.String(), "every pending migration applied to the copy")
	assert.Contains(t, e.out.String(), "The live database was not touched")
	assert.Empty(t, e.tempDatabases(), "the temporary database is dropped")
	assert.Equal(t, before, e.countRows("BackupMarker"))
	var exists bool
	require.NoError(t, e.pool(e.srcURL).QueryRow(t.Context(), `SELECT to_regclass('"DryRunExtra"') IS NOT NULL`).Scan(&exists))
	assert.False(t, exists, "the extra migration ran on the copy, not on the live database")
	leftovers, readErr := os.ReadDir(e.workDir)
	require.NoError(t, readErr)
	assert.Empty(t, leftovers, "the staging directory is removed")
}

func TestDryRunWithNothingPendingSaysSo(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	_, err := e.dryRun()
	require.NoError(t, err)
	assert.Contains(t, e.out.String(), "0 pending")
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunReportsAFailingMigrationWithItsOwnExitCodeAndCleansUp(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	e.withExtraMigration("ALTER TABLE \"NoSuchTable\" ADD COLUMN \"X\" TEXT;\n")
	_, err := e.dryRun()
	require.ErrorIs(t, err, errDryRunMigrate)
	assert.Equal(t, exitDryRunMigrate, exitCode(err))
	assert.Contains(t, err.Error(), "the live database was not touched")
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunFailsClearlyOnADamagedBackup(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	data[backup.HeaderSize+7] ^= 0x01
	require.NoError(t, os.WriteFile(file, data, 0o600))
	_, err = e.dryRun()
	require.ErrorIs(t, err, backup.ErrCorrupt)
	assert.Equal(t, exitCorruptBackup, exitCode(err))
	assert.Contains(t, err.Error(), backup.CodeCorrupt)
	assert.Empty(t, e.tempDatabases(), "no temporary database was made for a damaged file")
}

func TestDryRunFailsClearlyOnATruncatedBackup(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(file, data[:len(data)/2], 0o600))
	_, err = e.dryRun()
	require.Error(t, err)
	assert.Contains(t, []int{exitTruncated, exitCorruptBackup}, exitCode(err))
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunFailsClearlyWithTheWrongKey(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	other := filepath.Join(t.TempDir(), "other-key")
	require.NoError(t, os.WriteFile(other, []byte(randomHex(t, backup.KeySize)+"\n"), 0o600))
	e.keyFile = other
	_, err := e.dryRun()
	require.ErrorIs(t, err, backup.ErrWrongKey)
	assert.Equal(t, exitWrongKey, exitCode(err))
	assert.Contains(t, err.Error(), backup.CodeWrongKey)
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunNeedsARoleThatMayCreateDatabasesAndSaysHowToFixIt(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	role := "bk_role_" + randomHex(t, 4)
	_, err := e.admin.Exec(t.Context(), fmt.Sprintf("CREATE ROLE %s LOGIN NOCREATEDB PASSWORD 'plain-test-pw'", pgx.Identifier{role}.Sanitize()))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, dropErr := e.admin.Exec(context.Background(), "DROP ROLE IF EXISTS "+pgx.Identifier{role}.Sanitize())
		require.NoError(t, dropErr)
	})
	limited, err := withUser(e.srcURL, role, "plain-test-pw")
	require.NoError(t, err)
	e.dbURL = limited
	_, err = e.dryRun()
	require.ErrorIs(t, err, errDryRunAdminRights)
	assert.Equal(t, exitDryRunCreate, exitCode(err))
	assert.Contains(t, err.Error(), "--admin-url-file")
	assert.NotContains(t, err.Error(), "plain-test-pw")
	assert.Empty(t, e.tempDatabases())

	adminFile := filepath.Join(t.TempDir(), "admin-url")
	require.NoError(t, os.WriteFile(adminFile, []byte(e.srcURL+"\n"), 0o600))
	_, err = e.dryRun("--admin-url-file", adminFile)
	require.NoError(t, err, e.out.String())
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunRefusesAnAdminAddressFileOthersCanRead(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	adminFile := filepath.Join(t.TempDir(), "admin-url")
	require.NoError(t, os.WriteFile(adminFile, []byte(e.srcURL+"\n"), 0o644)) //nolint:gosec // The test needs a file that is too open.
	_, err := e.dryRun("--admin-url-file", adminFile)
	require.ErrorIs(t, err, errDryRunAdminURL)
	assert.NotContains(t, err.Error(), e.password)
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunNeedsTheBackupKey(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	e.keyFile = ""
	_, err := e.dryRun()
	require.ErrorIs(t, err, errKeyRequired)
}

func withUser(raw, user, password string) (string, error) {
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable", user, password, cfg.ConnConfig.Host, cfg.ConnConfig.Port, cfg.ConnConfig.Database), nil
}

func (e *backupEnv) countRows(table string) int64 {
	e.t.Helper()
	var n int64
	require.NoError(e.t, e.pool(e.srcURL).QueryRow(e.t.Context(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n))
	return n
}
