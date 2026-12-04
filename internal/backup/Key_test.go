package backup_test

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/backup"
)

func TestReadKeyFile(t *testing.T) {
	key := testKey(t)
	tests := []struct {
		name    string
		content []byte
		mode    os.FileMode
		wantErr string
	}{
		{"hex with a newline", []byte(hex.EncodeToString(key) + "\n"), 0o600, ""},
		{"hex without a newline", []byte(hex.EncodeToString(key)), 0o400, ""},
		{"hex with spaces around it", []byte("  " + hex.EncodeToString(key) + "  "), 0o400, "exactly 32 raw bytes or 64 hex"},
		{"hex with two newlines", []byte(hex.EncodeToString(key) + "\n\n"), 0o600, "exactly 32 raw bytes or 64 hex"},
		{"hex with a carriage return", []byte(hex.EncodeToString(key) + "\r\n"), 0o600, "exactly 32 raw bytes or 64 hex"},
		{"sixteen bytes", key[:16], 0o600, "exactly 32 raw bytes or 64 hex"},
		{"forty raw bytes", append(append([]byte{}, key...), key[:8]...), 0o600, "exactly 32 raw bytes or 64 hex"},
		{"two values only", bytes.Repeat([]byte{0xAA, 0x55}, backup.KeySize/2), 0o600, "too little variety"},
		{"a counter", []byte("0123456789abcdef0123456789abcdef"), 0o600, "too little variety"},
		{"raw bytes", key, 0o600, ""},
		{"too short", []byte("abcd"), 0o600, "exactly 32 raw bytes or 64 hex"},
		{"not hex", []byte(strings.Repeat("zz", backup.KeySize)), 0o600, "not valid hex"},
		{"one repeated byte", []byte(strings.Repeat("a", backup.KeySize)), 0o600, "too little variety"},
		{"open to the group", []byte(hex.EncodeToString(key)), 0o640, "open to other users"},
		{"open to everyone", []byte(hex.EncodeToString(key)), 0o644, "open to other users"},
		{"too large", []byte(strings.Repeat("a", 4096)), 0o600, "larger than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dhow-backup-key")
			require.NoError(t, os.WriteFile(path, tt.content, tt.mode))
			require.NoError(t, os.Chmod(path, tt.mode))
			got, err := backup.ReadKeyFile(path)
			if tt.wantErr != "" {
				require.ErrorIs(t, err, backup.ErrKeyFile)
				assert.Contains(t, err.Error(), tt.wantErr)
				assert.Equal(t, backup.CodeKeyFile, backup.CodeOf(err))
				assert.NotContains(t, err.Error(), string(tt.content), "an error never repeats the key")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, key, got)
		})
	}
}

func TestReadKeyFileRefusesLinksAndMissingFiles(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	require.NoError(t, os.WriteFile(real, []byte(hex.EncodeToString(testKey(t))), 0o600))
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(real, link))
	_, err := backup.ReadKeyFile(link)
	require.ErrorIs(t, err, backup.ErrKeyFile)
	_, err = backup.ReadKeyFile(filepath.Join(dir, "missing"))
	require.ErrorIs(t, err, backup.ErrKeyFile)
	_, err = backup.ReadKeyFile(dir)
	require.ErrorIs(t, err, backup.ErrKeyFile)
}

func TestReadKeyFileAcceptsOnlyAPlainInheritedDescriptorPath(t *testing.T) {
	key := testKey(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "key")
	require.NoError(t, os.WriteFile(path, []byte(hex.EncodeToString(key)), 0o600))
	f, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	fd := strconv.Itoa(int(f.Fd()))
	got, err := backup.ReadKeyFile("/dev/fd/" + fd)
	require.NoError(t, err)
	assert.Equal(t, key, got)
	for _, bad := range []string{"/dev/fd/../etc/x", "/dev/fd/" + fd + "/x", "/dev/fd/" + fd + "/../" + fd, "/dev/fd/", "/dev/fd/x"} {
		_, err := backup.ReadKeyFile(bad)
		require.ErrorIs(t, err, backup.ErrKeyFile, bad)
	}
}
