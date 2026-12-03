package backup_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/backup"
)

const sealedChunk = backup.ChunkSize + backup.TagSize

var fixedTime = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func testKey(t testing.TB) []byte {
	t.Helper()
	key := make([]byte, backup.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	return key
}

func randomBytes(t testing.TB, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return b
}

func partOf(name, kind string, data []byte) backup.Part {
	sum := sha256.Sum256(data)
	return backup.Part{Name: name, Kind: kind, Size: int64(len(data)), Sha256: hex.EncodeToString(sum[:])}
}

func manifestFor(parts ...backup.Part) backup.Manifest {
	return backup.Manifest{
		FormatVersion: backup.FormatVersion, DhowVersion: "1.2.3", SchemaVersion: 52, SchemaFloor: "1.0.0",
		CreatedAt: fixedTime, Parts: parts, Excluded: []string{"DHOW_BLOB_DIR"},
	}
}

func buildBackup(t testing.TB, key []byte, db, cfg []byte) []byte {
	t.Helper()
	m := manifestFor(partOf(backup.PartDatabase, backup.KindDatabase, db), partOf(backup.PartConfig, backup.KindConfig, cfg))
	var out bytes.Buffer
	require.NoError(t, backup.Write(&out, key, m, func(p backup.Part) (io.ReadCloser, error) {
		if p.Name == backup.PartDatabase {
			return io.NopCloser(bytes.NewReader(db)), nil
		}
		return io.NopCloser(bytes.NewReader(cfg)), nil
	}))
	return out.Bytes()
}
