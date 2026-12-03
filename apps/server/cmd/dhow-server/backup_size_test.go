package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

const oversizeMargin = 12 << 20

func TestAnOversizedFileIsRemovedAndExitsWithTheLimitCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.dhowbak")
	require.NoError(t, os.WriteFile(path, make([]byte, 101), 0o600))
	require.NoError(t, requireFileWithinLimit(path, 0))
	require.NoError(t, requireFileWithinLimit(path, 101))
	err := requireFileWithinLimit(path, 100)
	require.ErrorIs(t, err, errTooLarge)
	assert.Equal(t, exitTooLarge, exitCodeOf(t, asBackupError(err)))
	assert.NoFileExists(t, path)
}

func TestCreateChecksTheRealSizeAfterWritingAndNeverPrunesThen(t *testing.T) {
	e := newBackupEnv(t)
	first := e.create()
	var size int64
	require.NoError(t, e.admin.QueryRow(t.Context(), "SELECT pg_database_size($1)", e.srcName).Scan(&size))
	limit := uint64(size) + 8<<20
	oversize := filepath.Join(t.TempDir(), "big-dump.sh")
	script := fmt.Sprintf("#!/bin/sh\nhead -c %d /dev/zero\n", limit+oversizeMargin)
	require.NoError(t, os.WriteFile(oversize, []byte(script), 0o700)) //nolint:gosec // The test needs an executable script.
	e.extraEnv = map[string]string{config.EnvBackupMaxBytes: strconv.FormatUint(limit, 10), config.EnvBackupKeep: "1"}
	e.now = e.now.Add(time.Hour)

	out, err := e.run("create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile, "--pg-dump", oversize)

	require.ErrorIs(t, err, errTooLarge)
	assert.Equal(t, exitTooLarge, exitCode(err))
	assert.NotContains(t, out, "Removed old backup")
	assert.FileExists(t, first, "the older backup stays")
	files, globErr := filepath.Glob(filepath.Join(e.outDir, "*"))
	require.NoError(t, globErr)
	assert.Equal(t, []string{first}, files, "the oversized file is gone and nothing else changed")
}
