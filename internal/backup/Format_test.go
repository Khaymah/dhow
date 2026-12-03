package backup_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/backup"
)

func readAllParts(t *testing.T, data, key []byte) (backup.Manifest, map[string][]byte, error) {
	t.Helper()
	got := map[string][]byte{}
	m, err := backup.Read(bytes.NewReader(data), key, func(_ backup.Manifest, p backup.Part, r io.Reader) error {
		b, err := io.ReadAll(r)
		got[p.Name] = b
		return err
	})
	return m, got, err
}

func TestRoundTripAcrossChunkBoundaries(t *testing.T) {
	key := testKey(t)
	tests := []struct {
		name   string
		db     int
		config int
	}{
		{"both empty", 0, 0},
		{"one byte", 1, 1},
		{"just under a chunk", backup.ChunkSize - 100, 10},
		{"just over a chunk", backup.ChunkSize + 1, 5},
		{"several chunks", 3*backup.ChunkSize + 100, 12345},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, cfg := randomBytes(t, tt.db), randomBytes(t, tt.config)
			file := buildBackup(t, key, db, cfg)
			m, got, err := readAllParts(t, file, key)
			require.NoError(t, err)
			assert.True(t, bytes.Equal(db, got[backup.PartDatabase]))
			assert.True(t, bytes.Equal(cfg, got[backup.PartConfig]))
			assert.Equal(t, "1.2.3", m.DhowVersion)
			assert.Equal(t, int64(52), m.SchemaVersion)
			assert.Equal(t, []string{"DHOW_BLOB_DIR"}, m.Excluded)
			assert.Equal(t, backup.ExpectedSize(m.PlainSize(manifestLength(t, file, key))), int64(len(file)))
		})
	}
}

func manifestLength(t *testing.T, file, key []byte) int {
	t.Helper()
	r, err := backup.NewReader(bytes.NewReader(file), key)
	require.NoError(t, err)
	prefix := make([]byte, 4)
	_, err = io.ReadFull(r, prefix)
	require.NoError(t, err)
	return int(prefix[0])<<24 | int(prefix[1])<<16 | int(prefix[2])<<8 | int(prefix[3])
}

func TestAChunkOfExactlyOneChunkSizeIsTheLastChunk(t *testing.T) {
	key := testKey(t)
	var out bytes.Buffer
	w, err := backup.NewWriter(&out, key)
	require.NoError(t, err)
	_, err = w.Write(make([]byte, backup.ChunkSize))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	assert.Equal(t, backup.HeaderSize+backup.ChunkSize+backup.TagSize, out.Len())
	r, err := backup.NewReader(&out, key)
	require.NoError(t, err)
	got, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Len(t, got, backup.ChunkSize)
}

func TestTwoFilesWithTheSameKeyShareNothing(t *testing.T) {
	key := testKey(t)
	db, cfg := randomBytes(t, 4096), randomBytes(t, 64)
	a, b := buildBackup(t, key, db, cfg), buildBackup(t, key, db, cfg)
	assert.NotEqual(t, a[:backup.HeaderSize], b[:backup.HeaderSize], "every file has its own salt")
	assert.NotEqual(t, a[backup.HeaderSize:], b[backup.HeaderSize:], "so the same counter nonce never meets the same key twice")
}

func TestTheHeaderIsFixed(t *testing.T) {
	file := buildBackup(t, testKey(t), []byte("db"), []byte("cfg"))
	assert.Equal(t, 62, backup.HeaderSize)
	assert.Equal(t, backup.Magic, string(file[:len(backup.Magic)]))
	assert.Equal(t, []byte{0, backup.FormatVersion}, file[len(backup.Magic):len(backup.Magic)+2])
}

func TestEveryDamageHasItsOwnCode(t *testing.T) {
	key := testKey(t)
	db, cfg := randomBytes(t, 3*backup.ChunkSize+100), randomBytes(t, 2048)
	good := buildBackup(t, key, db, cfg)
	chunk := func(i int) (int, int) {
		start := backup.HeaderSize + i*sealedChunk
		return start, start + sealedChunk
	}
	tests := []struct {
		name string
		edit func(b []byte) []byte
		want error
		code string
	}{
		{"one changed byte", func(b []byte) []byte {
			b[backup.HeaderSize+sealedChunk+10] ^= 0x01
			return b
		}, backup.ErrCorrupt, backup.CodeCorrupt},
		{"a changed byte in the last chunk", func(b []byte) []byte {
			b[len(b)-3] ^= 0x80
			return b
		}, backup.ErrCorrupt, backup.CodeCorrupt},
		{"a missing chunk", func(b []byte) []byte {
			s, e := chunk(1)
			return append(b[:s:s], b[e:]...)
		}, backup.ErrChunkMissing, backup.CodeChunkMissing},
		{"two swapped chunks", func(b []byte) []byte {
			s1, e1 := chunk(1)
			s2, e2 := chunk(2)
			swapped := append([]byte{}, b[:s1]...)
			swapped = append(swapped, b[s2:e2]...)
			swapped = append(swapped, b[s1:e1]...)
			return append(swapped, b[e2:]...)
		}, backup.ErrChunkOrder, backup.CodeChunkOrder},
		{"a file cut at a chunk boundary", func(b []byte) []byte {
			_, e := chunk(1)
			return b[:e]
		}, backup.ErrTruncated, backup.CodeTruncated},
		{"a file cut inside the last chunk", func(b []byte) []byte { return b[:len(b)-40] }, backup.ErrTruncated, backup.CodeTruncated},
		{"a file with only a header", func(b []byte) []byte { return b[:backup.HeaderSize] }, backup.ErrTruncated, backup.CodeTruncated},
		{"bytes after the last chunk", func(b []byte) []byte { return append(b, make([]byte, 100)...) }, backup.ErrTrailingData, backup.CodeTrailingData},
		{"a whole chunk after the last chunk", func(b []byte) []byte { return append(b, make([]byte, sealedChunk)...) }, backup.ErrTrailingData, backup.CodeTrailingData},
		{"a header cut short", func(b []byte) []byte { return b[:30] }, backup.ErrTruncated, backup.CodeTruncated},
		{"another file", func([]byte) []byte { return []byte("this is not a backup at all, only text") }, backup.ErrNotBackup, backup.CodeNotBackup},
		{"an empty file", func([]byte) []byte { return nil }, backup.ErrNotBackup, backup.CodeNotBackup},
		{"a newer format number", func(b []byte) []byte {
			b[len(backup.Magic)+1] = 2
			return b
		}, backup.ErrUnsupportedFormat, backup.CodeUnsupportedFormat},
		{"a changed salt", func(b []byte) []byte {
			b[len(backup.Magic)+6] ^= 0x01
			return b
		}, backup.ErrWrongKey, backup.CodeWrongKey},
	}
	seen := map[string]string{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := readAllParts(t, tt.edit(append([]byte{}, good...)), key)
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, tt.code, backup.CodeOf(err))
		})
		if other, ok := seen[tt.code]; ok && tt.code != backup.CodeCorrupt && tt.code != backup.CodeTruncated &&
			tt.code != backup.CodeNotBackup && tt.code != backup.CodeTrailingData {
			t.Errorf("%s and %s share the code %s", tt.name, other, tt.code)
		}
		seen[tt.code] = tt.name
	}
}

func TestAnotherKeyIsWrongKey(t *testing.T) {
	file := buildBackup(t, testKey(t), []byte("db"), []byte("cfg"))
	_, _, err := readAllParts(t, file, testKey(t))
	require.ErrorIs(t, err, backup.ErrWrongKey)
	_, _, err = readAllParts(t, file, []byte("short"))
	require.ErrorIs(t, err, backup.ErrKeySize)
}

func TestAReadFailureIsNotReportedAsDamage(t *testing.T) {
	key := testKey(t)
	file := buildBackup(t, key, randomBytes(t, 2*backup.ChunkSize), []byte("cfg"))
	broken := errors.New("disk read failed")
	_, err := backup.Read(io.MultiReader(bytes.NewReader(file[:backup.HeaderSize+10]), iotest.ErrReader(broken)), key, nil)
	require.ErrorIs(t, err, broken)
	assert.Empty(t, backup.CodeOf(err))
}

func TestWritingFailsWhenAPartChangesUnderTheWriter(t *testing.T) {
	key := testKey(t)
	db := []byte("database bytes")
	m := manifestFor(partOf(backup.PartDatabase, backup.KindDatabase, db), partOf(backup.PartConfig, backup.KindConfig, nil))
	var out bytes.Buffer
	err := backup.Write(&out, key, m, func(backup.Part) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader([]byte("database bytez"))), nil
	})
	require.ErrorIs(t, err, backup.ErrPartMismatch)
}

func TestAPartThatDoesNotMatchItsChecksumFailsTheRead(t *testing.T) {
	key := testKey(t)
	db := []byte("database bytes")
	m := manifestFor(partOf(backup.PartDatabase, backup.KindDatabase, db), partOf(backup.PartConfig, backup.KindConfig, nil))
	m.FormatVersion = backup.FormatVersion
	m.Parts[0].Sha256 = partOf("x", "x", []byte("other")).Sha256
	encoded, err := json.Marshal(m)
	require.NoError(t, err)
	var out bytes.Buffer
	w, err := backup.NewWriter(&out, key)
	require.NoError(t, err)
	_, err = w.Write(binary.BigEndian.AppendUint32(nil, uint32(len(encoded))))
	require.NoError(t, err)
	_, err = w.Write(append(encoded, db...))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	_, _, err = readAllParts(t, out.Bytes(), key)
	require.ErrorIs(t, err, backup.ErrPartMismatch)
	assert.Equal(t, backup.CodePartMismatch, backup.CodeOf(err))
}

func TestTheWriterAndReaderAgreeOnEveryBoundary(t *testing.T) {
	key := testKey(t)
	for _, n := range []int{0, 1, backup.ChunkSize - 1, backup.ChunkSize, backup.ChunkSize + 1, 2 * backup.ChunkSize, 2*backup.ChunkSize + 1} {
		want := randomBytes(t, n)
		var out bytes.Buffer
		w, err := backup.NewWriter(&out, key)
		require.NoError(t, err)
		_, err = w.Write(want)
		require.NoError(t, err)
		require.NoError(t, w.Close())
		require.NoError(t, w.Close(), "closing twice is harmless")
		assert.Equal(t, backup.ExpectedSize(int64(n)), int64(out.Len()), n)
		r, err := backup.NewReader(&out, key)
		require.NoError(t, err)
		got, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.True(t, bytes.Equal(want, got), n)
	}
}

func TestAManifestThatIsNotValidIsRefused(t *testing.T) {
	good := manifestFor(partOf(backup.PartDatabase, backup.KindDatabase, []byte("x")), partOf(backup.PartConfig, backup.KindConfig, nil))
	tests := []struct {
		name string
		edit func(m *backup.Manifest)
	}{
		{"no parts", func(m *backup.Manifest) { m.Parts = nil }},
		{"a part name with a slash", func(m *backup.Manifest) { m.Parts[0].Name = "../x" }},
		{"a negative size", func(m *backup.Manifest) { m.Parts[0].Size = -1 }},
		{"a short checksum", func(m *backup.Manifest) { m.Parts[0].Sha256 = "abcd" }},
		{"a repeated part", func(m *backup.Manifest) { m.Parts = append(m.Parts, m.Parts[0]) }},
		{"no database part", func(m *backup.Manifest) { m.Parts = m.Parts[1:] }},
		{"no config part", func(m *backup.Manifest) { m.Parts = m.Parts[:1] }},
		{"the parts in another order", func(m *backup.Manifest) { m.Parts[0], m.Parts[1] = m.Parts[1], m.Parts[0] }},
		{"a database part of the wrong kind", func(m *backup.Manifest) { m.Parts[0].Kind = backup.KindConfig }},
		{"an extra part", func(m *backup.Manifest) { m.Parts = append(m.Parts, partOf("extra.bin", "x", nil)) }},
		{"no date", func(m *backup.Manifest) { m.CreatedAt = time.Time{} }},
		{"a relative config path", func(m *backup.Manifest) {
			m.ConfigRoots = []backup.ConfigRoot{{Name: "c0", SourcePath: "etc/dhow", Directory: true}}
		}},
		{"a config root with a bad name", func(m *backup.Manifest) {
			m.ConfigRoots = []backup.ConfigRoot{{Name: "../etc", SourcePath: "/etc/dhow", Directory: true}}
		}},
		{"a bad key check value", func(m *backup.Manifest) { m.Keyring = []backup.KekCheck{{Version: 1, CheckValue: "zz"}} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := good
			m.Parts = append([]backup.Part{}, good.Parts...)
			tt.edit(&m)
			require.ErrorIs(t, m.Validate(), backup.ErrManifest)
		})
	}
	require.NoError(t, good.Validate())
}

func TestAChunkFromAnotherBackupWithTheSameKeyIsRefused(t *testing.T) {
	key := testKey(t)
	cfg := randomBytes(t, 2048)
	a := buildBackup(t, key, randomBytes(t, 3*backup.ChunkSize), cfg)
	b := buildBackup(t, key, randomBytes(t, 3*backup.ChunkSize), cfg)
	start, end := backup.HeaderSize+sealedChunk, backup.HeaderSize+2*sealedChunk
	spliced := append([]byte{}, a...)
	copy(spliced[start:end], b[start:end])
	_, _, err := readAllParts(t, spliced, key)
	require.ErrorIs(t, err, backup.ErrCorrupt)
	assert.Equal(t, backup.CodeCorrupt, backup.CodeOf(err))
}

func TestAFullSizeFinalChunkCannotBeCutOrExtended(t *testing.T) {
	key := testKey(t)
	var out bytes.Buffer
	w, err := backup.NewWriter(&out, key)
	require.NoError(t, err)
	_, err = w.Write(randomBytes(t, 2*backup.ChunkSize))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	full := out.Bytes()
	require.Len(t, full, backup.HeaderSize+2*sealedChunk)
	drain := func(data []byte) error {
		r, err := backup.NewReader(bytes.NewReader(data), key)
		require.NoError(t, err)
		_, err = io.Copy(io.Discard, r)
		return err
	}
	require.NoError(t, drain(full))
	require.ErrorIs(t, drain(full[:backup.HeaderSize+sealedChunk]), backup.ErrTruncated, "the first chunk is not marked last, so dropping the real last chunk shows")
	extended := append(append([]byte{}, full...), full[backup.HeaderSize+sealedChunk:]...)
	require.ErrorIs(t, drain(extended), backup.ErrTrailingData, "a copy of the last chunk after the end shows")
}
