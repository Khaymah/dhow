package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/backup"
)

const (
	sealedChunkBytes = backup.ChunkSize + backup.TagSize
	exitTruncated    = 84
)

func TestVerifyFailsWithADistinctCodeForEachDamage(t *testing.T) {
	e := newBackupEnv(t)
	e.addNoise()
	file := e.create()
	good, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Greater(t, len(good), backup.HeaderSize+3*sealedChunkBytes, "the backup has several chunks")
	chunk := func(i int) (int, int) {
		start := backup.HeaderSize + i*sealedChunkBytes
		return start, start + sealedChunkBytes
	}
	tests := []struct {
		name string
		edit func(b []byte) []byte
		want error
		exit int
	}{
		{"one changed byte", func(b []byte) []byte {
			b[backup.HeaderSize+sealedChunkBytes+7] ^= 0x01
			return b
		}, backup.ErrCorrupt, 83},
		{"a missing chunk", func(b []byte) []byte {
			s, end := chunk(1)
			return append(b[:s:s], b[end:]...)
		}, backup.ErrChunkMissing, 85},
		{"two swapped chunks", func(b []byte) []byte {
			s1, e1 := chunk(1)
			s2, e2 := chunk(2)
			swapped := append([]byte{}, b[:s1]...)
			swapped = append(swapped, b[s2:e2]...)
			swapped = append(swapped, b[s1:e1]...)
			return append(swapped, b[e2:]...)
		}, backup.ErrChunkOrder, 86},
		{"a file cut at a chunk boundary", func(b []byte) []byte {
			_, end := chunk(1)
			return b[:end]
		}, backup.ErrTruncated, exitTruncated},
		{"a file cut inside a chunk", func(b []byte) []byte { return b[:len(b)-100] }, backup.ErrTruncated, exitTruncated},
		{"bytes after the end", func(b []byte) []byte { return append(b, 1, 2, 3) }, backup.ErrTrailingData, 87},
		{"not a backup", func([]byte) []byte { return []byte("plain text") }, backup.ErrNotBackup, 80},
	}
	seen := map[int]string{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			damaged := filepath.Join(t.TempDir(), "damaged.dhowbak")
			require.NoError(t, os.WriteFile(damaged, tt.edit(append([]byte{}, good...)), 0o600))
			_, err := e.run("verify", damaged, "--key-file", e.keyFile)
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, tt.exit, exitCode(err))
			assert.Contains(t, err.Error(), backup.CodeOf(tt.want))
		})
		if tt.exit != exitTruncated {
			if other, ok := seen[tt.exit]; ok {
				t.Errorf("%s and %s share the exit code %d", tt.name, other, tt.exit)
			}
			seen[tt.exit] = tt.name
		}
	}
	_, err = e.run("verify", file, "--key-file", e.keyFile)
	require.NoError(t, err, "the untouched file still verifies")
}

func TestVerifyWithAnotherKeyIsAWrongKey(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	other := filepath.Join(t.TempDir(), "other-key")
	require.NoError(t, os.WriteFile(other, []byte(randomHex(t, backup.KeySize)), 0o600))
	_, err := e.run("verify", file, "--key-file", other)
	require.ErrorIs(t, err, backup.ErrWrongKey)
	assert.Equal(t, 82, exitCode(err))
}
