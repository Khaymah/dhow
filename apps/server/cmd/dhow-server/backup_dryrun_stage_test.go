package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
	"github.com/Khaymah/dhow/internal/backup"
)

func (e *backupEnv) stagedDuringMigration(extraSQL string) *[]string {
	e.t.Helper()
	if extraSQL != "" {
		e.withExtraMigration(extraSQL)
	}
	inner := e.migrator
	staged := &[]string{}
	e.migrator = func(pool *pgxpool.Pool, bin migrations.Binary) (*migrations.Migrator, error) {
		dirs, err := filepath.Glob(filepath.Join(e.workDir, ".staging-*"))
		require.NoError(e.t, err)
		for _, dir := range dirs {
			entries, readErr := os.ReadDir(dir)
			require.NoError(e.t, readErr)
			for _, entry := range entries {
				*staged = append(*staged, entry.Name())
			}
		}
		if inner != nil {
			return inner(pool, bin)
		}
		return migrations.NewMigrator(pool, bin)
	}
	return staged
}

func TestADryRunStagesOnlyTheDatabasePartAndLeavesNothingBehind(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	staged := e.stagedDuringMigration("")
	_, err := e.dryRun()
	require.NoError(t, err, e.out.String())
	assert.Equal(t, []string{backup.PartDatabase}, *staged, "the config part never reaches the disk")
	leftovers, readErr := os.ReadDir(e.workDir)
	require.NoError(t, readErr)
	assert.Empty(t, leftovers)
}

func TestAFailedDryRunNeverStagedTheConfigPartEither(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	staged := e.stagedDuringMigration("ALTER TABLE \"NoSuchTable\" ADD COLUMN \"X\" TEXT;\n")
	_, err := e.dryRun()
	require.ErrorIs(t, err, errDryRunMigrate)
	assert.Equal(t, []string{backup.PartDatabase}, *staged)
	leftovers, readErr := os.ReadDir(e.workDir)
	require.NoError(t, readErr)
	assert.Empty(t, leftovers)
}

func TestARestoreStillStagesBothParts(t *testing.T) {
	require.NoError(t, requireStaged(t.TempDir()), "no parts are required of an empty list")
	dir := t.TempDir()
	require.ErrorIs(t, requireStaged(dir, backup.PartDatabase), backup.ErrManifest)
	require.NoError(t, os.WriteFile(filepath.Join(dir, backup.PartDatabase), []byte("x"), 0o600))
	require.NoError(t, requireStaged(dir, backup.PartDatabase))
	require.ErrorIs(t, requireStaged(dir, backup.PartDatabase, backup.PartConfig), backup.ErrManifest)
}
