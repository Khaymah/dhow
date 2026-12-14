package executor

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
	packing "github.com/Khaymah/dhow/internal/archive"
)

const plantedValue = "s3cr3t-deploy-token-9f8e7d"

type namedFile struct {
	name string
	data []byte
}

func zipOf(t *testing.T, files ...namedFile) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range files {
		w, err := zw.Create(f.name)
		require.NoError(t, err)
		_, err = w.Write(f.data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return b.Bytes()
}

func tarOf(t *testing.T, files ...namedFile) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, f := range files {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.data)), Typeflag: tar.TypeReg}))
		_, err := tw.Write(f.data)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	return b.Bytes()
}

func gzipOf(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	gw := gzip.NewWriter(&b)
	gw.Name = name
	_, err := gw.Write(data)
	require.NoError(t, err)
	require.NoError(t, gw.Close())
	return b.Bytes()
}

func artifactOf(t *testing.T, files ...namedFile) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "artifact.tar.gz")
	out, err := os.Create(path)
	require.NoError(t, err)
	gw := gzip.NewWriter(out)
	tw := tar.NewWriter(gw)
	for _, f := range files {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.data)), Typeflag: tar.TypeReg}))
		_, err := tw.Write(f.data)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())
	require.NoError(t, out.Close())
	return path
}

type scanned struct {
	name  string
	hit   bool
	err   error
	lines []string
}

func scanArtifact(t *testing.T, files ...namedFile) scanned {
	t.Helper()
	m := masking.New()
	require.True(t, m.Add([]byte(plantedValue)))
	var res scanned
	sc := &innerScan{
		finder: m.Finder, dir: t.TempDir(), hide: m.MaskString, buf: make([]byte, scanBuffer), left: config.ScanTotalInnerBytes,
		say: func(format string, args ...any) { res.lines = append(res.lines, fmt.Sprintf(format, args...)) },
	}
	res.name, res.hit, res.err = sc.packed(artifactOf(t, files...))
	sc.flush()
	return res
}

func padded(secret string) []byte {
	var b strings.Builder
	for i := range 120 {
		fmt.Fprintf(&b, "line %d of the build output, nothing special here %d\n", i, i*i)
	}
	b.WriteString("token=" + secret + "\n")
	for i := range 120 {
		fmt.Fprintf(&b, "trailer %d keeps going with more words %d\n", i, i*7)
	}
	return []byte(b.String())
}

func TestASecretOneLevelInsideACompressedFileIsFound(t *testing.T) {
	secret := padded(plantedValue)
	tests := []struct {
		name string
		file namedFile
		want string
	}{
		{"zip", namedFile{"bundle.zip", zipOf(t, namedFile{"conf/app.env", secret})}, "bundle.zip!conf/app.env"},
		{"tar", namedFile{"bundle.tar", tarOf(t, namedFile{"conf/app.env", secret})}, "bundle.tar!conf/app.env"},
		{"tar.gz", namedFile{"bundle.tar.gz", gzipOf(t, "", tarOf(t, namedFile{"conf/app.env", secret}))}, "bundle.tar.gz!conf/app.env"},
		{"gz", namedFile{"app.log.gz", gzipOf(t, "app.log", secret)}, "app.log.gz!app.log"},
		{"a renamed zip", namedFile{"photo.png", zipOf(t, namedFile{"a.txt", secret})}, "photo.png!a.txt"},
		{"a tar.gz entry name", namedFile{"names.tgz", gzipOf(t, "", tarOf(t, namedFile{"leak-" + plantedValue, padded("clean")}))}, "names.tgz!leak-" + plantedValue},
		{"a zip entry name", namedFile{"bundle.zip", zipOf(t, namedFile{"leak-" + plantedValue + ".txt", []byte("x")})}, "bundle.zip"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if strings.Contains(tt.want, nameSeparator) && tt.file.name != "bundle.tar" {
				require.False(t, bytes.Contains(tt.file.data, []byte(plantedValue)), "only the inside of the compressed file holds the secret")
			}
			res := scanArtifact(t, namedFile{"readme.txt", []byte("clean")}, tt.file, namedFile{"tail.txt", []byte("clean")})
			require.NoError(t, res.err)
			assert.True(t, res.hit)
			assert.Equal(t, tt.want, res.name)
		})
	}
}

func TestACleanArtifactWithCompressedFilesPasses(t *testing.T) {
	clean := []byte("nothing to hide here\n")
	res := scanArtifact(t,
		namedFile{"a.zip", zipOf(t, namedFile{"x.txt", clean}, namedFile{"dir/", nil})},
		namedFile{"b.tgz", gzipOf(t, "", tarOf(t, namedFile{"y.txt", clean}))},
		namedFile{"c.gz", gzipOf(t, "c", clean)},
		namedFile{"d.tar", tarOf(t, namedFile{"z.txt", clean})},
		namedFile{"plain.txt", clean},
	)
	require.NoError(t, res.err)
	assert.False(t, res.hit)
	assert.Empty(t, res.lines)
}

func TestARawSecretNextToACompressedFileIsStillFound(t *testing.T) {
	res := scanArtifact(t, namedFile{"a.zip", zipOf(t, namedFile{"x", []byte("clean")})}, namedFile{"raw.txt", []byte(plantedValue)})
	require.NoError(t, res.err)
	assert.True(t, res.hit)
	assert.Equal(t, "raw.txt", res.name)
}

func TestOnlyOneLevelOfCompressionIsOpened(t *testing.T) {
	secret := padded(plantedValue)
	nestedZip := zipOf(t, namedFile{"inner.zip", zipOf(t, namedFile{"deep.txt", secret})})
	nestedGz := gzipOf(t, "", tarOf(t, namedFile{"inner.gz", gzipOf(t, "x", secret)}))
	for name, file := range map[string]namedFile{"zip in zip": {"n.zip", nestedZip}, "gz in tar.gz": {"n.tgz", nestedGz}} {
		t.Run(name, func(t *testing.T) {
			require.False(t, bytes.Contains(file.data, []byte(plantedValue)))
			res := scanArtifact(t, file)
			require.NoError(t, res.err)
			assert.False(t, res.hit, "the second level is not opened")
		})
	}
}

func TestAnEncryptedZipEntryIsSkippedAndReportedWhileTheRestIsScanned(t *testing.T) {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "locked.bin", Method: zip.Store, Flags: zipEncrypted, CompressedSize64: 4, UncompressedSize64: 4})
	require.NoError(t, err)
	_, err = w.Write([]byte("\x00\x01\x02\x03"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	locked := b.Bytes()

	res := scanArtifact(t, namedFile{"vault.zip", locked})
	require.NoError(t, res.err)
	assert.False(t, res.hit)
	require.Len(t, res.lines, 1)
	assert.Contains(t, res.lines[0], `"locked.bin" inside "vault.zip" was not checked for secrets (encrypted)`)
	assert.NotContains(t, strings.Join(res.lines, "\n"), plantedValue)

	var mixed bytes.Buffer
	zw = zip.NewWriter(&mixed)
	w, err = zw.CreateRaw(&zip.FileHeader{Name: "locked.bin", Method: zip.Store, Flags: zipEncrypted, CompressedSize64: 1, UncompressedSize64: 1})
	require.NoError(t, err)
	_, err = w.Write([]byte{0})
	require.NoError(t, err)
	open, err := zw.Create("open.txt")
	require.NoError(t, err)
	_, err = open.Write(padded(plantedValue))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.False(t, bytes.Contains(mixed.Bytes(), []byte(plantedValue)))
	res = scanArtifact(t, namedFile{"vault.zip", mixed.Bytes()})
	require.NoError(t, res.err)
	assert.True(t, res.hit)
	assert.Equal(t, "vault.zip!open.txt", res.name)
}

func TestTheReportOfSkippedFilesIsCapped(t *testing.T) {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	total := config.ScanReportMax + 5
	for i := range total {
		w, err := zw.CreateRaw(&zip.FileHeader{Name: fmt.Sprintf("locked-%d", i), Method: zip.Store, Flags: zipEncrypted, CompressedSize64: 1, UncompressedSize64: 1})
		require.NoError(t, err)
		_, err = w.Write([]byte{0})
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	res := scanArtifact(t, namedFile{"vault.zip", b.Bytes()})
	require.NoError(t, res.err)
	assert.Len(t, res.lines, config.ScanReportMax+1)
	assert.Contains(t, res.lines[len(res.lines)-1], "5 more files")
}

func zeros(t *testing.T, n int) io.Reader {
	t.Helper()
	return io.LimitReader(zeroReader{}, int64(n))
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func bombZip(t *testing.T, size int) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestCompression) })
	w, err := zw.Create("zeros.bin")
	require.NoError(t, err)
	_, err = io.Copy(w, zeros(t, size))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return b.Bytes()
}

func TestAZipBombIsRefusedByTheRatioLimit(t *testing.T) {
	bomb := bombZip(t, 16<<20)
	require.Less(t, len(bomb), 1<<20, "the fixture really is a bomb")
	res := scanArtifact(t, namedFile{"bomb.zip", bomb})
	require.ErrorIs(t, res.err, ErrScanLimit)
	assert.False(t, res.hit)
}

func TestAGzipBombIsRefusedByTheRatioLimit(t *testing.T) {
	var b bytes.Buffer
	gw, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	require.NoError(t, err)
	_, err = io.Copy(gw, zeros(t, 16<<20))
	require.NoError(t, err)
	require.NoError(t, gw.Close())
	res := scanArtifact(t, namedFile{"bomb.gz", b.Bytes()})
	require.ErrorIs(t, res.err, ErrScanLimit)
}

func TestATarGzBombIsRefusedByTheRatioLimit(t *testing.T) {
	var tarball bytes.Buffer
	tw := tar.NewWriter(&tarball)
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "zeros", Mode: 0o644, Size: 16 << 20, Typeflag: tar.TypeReg}))
	_, err := io.Copy(tw, zeros(t, 16<<20))
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	var b bytes.Buffer
	gw, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	require.NoError(t, err)
	_, err = gw.Write(tarball.Bytes())
	require.NoError(t, err)
	require.NoError(t, gw.Close())
	res := scanArtifact(t, namedFile{"bomb.tgz", b.Bytes()})
	require.ErrorIs(t, res.err, ErrScanLimit)
}

func TestAZipWithTooManyEntriesIsRefused(t *testing.T) {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for i := 0; i <= packing.MaxEntries; i++ {
		_, err := zw.CreateRaw(&zip.FileHeader{Name: fmt.Sprintf("f%d", i), Method: zip.Store})
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	res := scanArtifact(t, namedFile{"many.zip", b.Bytes()})
	require.ErrorIs(t, res.err, ErrScanLimit)
}

func TestTheTotalBudgetOfAnArtifactIsShared(t *testing.T) {
	m := masking.New()
	require.True(t, m.Add([]byte(plantedValue)))
	sc := &innerScan{
		finder: m.Finder, dir: t.TempDir(), hide: m.MaskString, buf: make([]byte, scanBuffer), left: 1 << 10,
		say: func(string, ...any) {},
	}
	_, hit, err := sc.packed(artifactOf(t, namedFile{"a.gz", gzipOf(t, "a", bytes.Repeat([]byte("x"), 4<<10))}))
	assert.False(t, hit)
	require.ErrorIs(t, err, ErrScanLimit)
}

func TestADamagedCompressedFileIsReportedNotFatal(t *testing.T) {
	damaged := append([]byte("PK\x03\x04"), bytes.Repeat([]byte{7}, 64)...)
	res := scanArtifact(t, namedFile{"broken.zip", damaged}, namedFile{"broken.gz", append([]byte{0x1f, 0x8b}, bytes.Repeat([]byte{9}, 64)...)})
	require.NoError(t, res.err)
	assert.False(t, res.hit)
	assert.Len(t, res.lines, 2)
	for _, l := range res.lines {
		assert.Contains(t, l, "damaged")
	}
}

func TestASecretIsNotRepeatedInTheReport(t *testing.T) {
	res := scanArtifact(t, namedFile{"a.zip", zipOf(t, namedFile{"x.txt", []byte("clean")})}, namedFile{"b.gz", []byte{0x1f, 0x8b, 1, 2, 3, 4, 5}})
	require.NoError(t, res.err)
	assert.NotContains(t, strings.Join(res.lines, "\n"), plantedValue)
}
