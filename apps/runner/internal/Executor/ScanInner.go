package executor

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"errors"
	"io"
	"os"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
	packing "github.com/Khaymah/dhow/internal/archive"
)

const (
	peekBytes     = 512
	tarMagicAt    = 257
	zipEncrypted  = 0x1
	nameSeparator = "!"
)

var (
	ErrScanLimit = errors.New("a compressed file inside the artifact is too large, too compressed or has too many entries to check")

	zipMagic  = []byte("PK\x03\x04")
	gzipMagic = []byte{0x1f, 0x8b}
	tarMagic  = []byte("ustar")
)

type containerKind int

const (
	kindNone containerKind = iota
	kindZip
	kindGzip
	kindTar
)

func kindOf(head []byte) containerKind {
	switch {
	case bytes.HasPrefix(head, zipMagic):
		return kindZip
	case bytes.HasPrefix(head, gzipMagic):
		return kindGzip
	case len(head) >= tarMagicAt+len(tarMagic) && bytes.Equal(head[tarMagicAt:tarMagicAt+len(tarMagic)], tarMagic):
		return kindTar
	}
	return kindNone
}

type innerScan struct {
	finder   func() *masking.Finder
	dir      string
	say      func(format string, args ...any)
	hide     func(string) string
	buf      []byte
	left     int64
	reported int
}

type container struct {
	s     *innerScan
	name  string
	size  int64
	total int64
}

type boundedReader struct {
	r io.Reader
	c *container
}

func (b *boundedReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.c.total += int64(n)
	b.c.s.left -= int64(n)
	if b.c.total > config.ScanInnerMaxBytes || b.c.s.left < 0 || b.c.tooCompressed() {
		return n, ErrScanLimit
	}
	return n, err
}

func (c *container) tooCompressed() bool {
	return c.total > config.ScanRatioFloor && c.total > c.size*config.ScanInnerMaxRatio
}

type findWriter struct {
	f   *masking.Finder
	hit bool
}

func (w *findWriter) Write(p []byte) (int, error) {
	if !w.hit && w.f.Found(p) {
		w.hit = true
	}
	return len(p), nil
}

func softFailure(err error) bool {
	var corrupt flate.CorruptInputError
	return errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm) ||
		errors.Is(err, gzip.ErrHeader) || errors.Is(err, gzip.ErrChecksum) || errors.Is(err, tar.ErrHeader) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &corrupt)
}

func (s *innerScan) skip(outer, inner, why string) {
	s.reported++
	if s.reported > config.ScanReportMax {
		return
	}
	s.say("dhow: warning: %q inside %q was not checked for secrets (%s)", s.hide(inner), s.hide(outer), why)
}

func (s *innerScan) flush() {
	if s.reported > config.ScanReportMax {
		s.say("dhow: warning: %d more files inside compressed files were not checked for secrets", s.reported-config.ScanReportMax)
	}
}

func (s *innerScan) entry(raw *masking.Finder, tr io.Reader, hdr *tar.Header) (string, bool, error) {
	if hdr.Typeflag != tar.TypeReg || hdr.Size < int64(len(zipMagic)) {
		hit, err := found(raw, tr, s.buf)
		return hdr.Name, hit, err
	}
	br := bufio.NewReaderSize(tr, peekBytes)
	head, err := br.Peek(peekBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", false, err
	}
	c := &container{s: s, name: hdr.Name, size: max(hdr.Size, 1)}
	var inner string
	var hit bool
	switch kindOf(head) {
	case kindZip:
		inner, hit, err = c.zip(raw, br)
	case kindGzip:
		inner, hit, err = c.gzip(raw, br)
	case kindTar:
		inner, hit, err = c.tar(raw, br)
	default:
		hit, err = found(raw, br, s.buf)
		return hdr.Name, hit, err
	}
	if hit && inner != "" {
		return hdr.Name + nameSeparator + inner, true, nil
	}
	return hdr.Name, hit, err
}

func (c *container) rest(raw *masking.Finder, r io.Reader) (bool, error) {
	return found(raw, r, c.s.buf)
}

func (c *container) zip(raw *masking.Finder, r io.Reader) (string, bool, error) {
	spool, err := os.CreateTemp(c.s.dir, "scan-*.zip")
	if err != nil {
		return "", false, err
	}
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spool.Name())
	}()
	hit, err := found(raw, io.TeeReader(r, spool), c.s.buf)
	if err != nil || hit {
		return "", hit, err
	}
	zr, err := zip.NewReader(spool, c.size)
	if err != nil {
		return c.unreadable(err)
	}
	if len(zr.File) > packing.MaxEntries {
		return "", false, ErrScanLimit
	}
	inner := c.s.finder()
	for _, zf := range zr.File {
		name, hit, err := c.zipEntry(inner, zf)
		if err != nil || hit {
			return name, hit, err
		}
	}
	return "", false, nil
}

func (c *container) zipEntry(inner *masking.Finder, zf *zip.File) (string, bool, error) {
	inner.Reset()
	if inner.Found([]byte(zf.Name)) {
		return zf.Name, true, nil
	}
	if zf.FileInfo().IsDir() {
		return "", false, nil
	}
	if zf.Flags&zipEncrypted != 0 {
		c.s.skip(c.name, zf.Name, "encrypted")
		return "", false, nil
	}
	rc, err := zf.Open()
	if err != nil {
		if softFailure(err) {
			c.s.skip(c.name, zf.Name, "unsupported or encrypted")
			return "", false, nil
		}
		return "", false, err
	}
	defer func() { _ = rc.Close() }()
	inner.Reset()
	hit, err := found(inner, &boundedReader{r: rc, c: c}, c.s.buf)
	if err != nil && softFailure(err) {
		c.s.skip(c.name, zf.Name, "damaged")
		return "", false, nil
	}
	return zf.Name, hit, err
}

func (c *container) unreadable(err error) (string, bool, error) {
	if softFailure(err) {
		c.s.skip(c.name, c.name, "damaged")
		return "", false, nil
	}
	return "", false, err
}

func (c *container) gzip(raw *masking.Finder, r io.Reader) (string, bool, error) {
	rawScan := &findWriter{f: raw}
	gz, err := gzip.NewReader(io.TeeReader(r, rawScan))
	if err != nil {
		if softFailure(err) {
			c.s.skip(c.name, c.name, "damaged")
			hit, err := c.rest(raw, r)
			return "", hit, err
		}
		return "", false, err
	}
	defer func() { _ = gz.Close() }()
	inner := c.s.finder()
	if inner.Found([]byte(gz.Name)) {
		return gz.Name, true, nil
	}
	br := bufio.NewReaderSize(&boundedReader{r: gz, c: c}, peekBytes)
	name, hit := gz.Name, false
	head, err := br.Peek(peekBytes)
	if err == nil || errors.Is(err, io.EOF) {
		if kindOf(head) == kindTar {
			name, hit, err = c.tarEntries(inner, br)
		} else {
			inner.Reset()
			hit, err = found(inner, br, c.s.buf)
		}
	}
	if err != nil {
		name, hit, err = "", false, c.settle(gz.Name, err)
	}
	if err != nil || hit {
		return name, hit, err
	}
	rawHit, err := found(raw, r, c.s.buf)
	return "", rawHit || rawScan.hit, err
}

func (c *container) settle(name string, err error) error {
	if softFailure(err) {
		c.s.skip(c.name, name, "damaged")
		return nil
	}
	return err
}

func (c *container) tar(raw *masking.Finder, r io.Reader) (string, bool, error) {
	rawScan := &findWriter{f: raw}
	name, hit, err := c.tarEntries(c.s.finder(), &boundedReader{r: io.TeeReader(r, rawScan), c: c})
	if err != nil {
		name, hit, err = "", false, c.settle(c.name, err)
	}
	if err != nil || hit {
		return name, hit, err
	}
	rawHit, err := found(raw, r, c.s.buf)
	return "", rawHit || rawScan.hit, err
}

func (c *container) tarEntries(inner *masking.Finder, r io.Reader) (string, bool, error) {
	tr := tar.NewReader(r)
	for entries := 0; ; entries++ {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		if entries >= packing.MaxEntries {
			return "", false, ErrScanLimit
		}
		inner.Reset()
		if inner.Found([]byte(hdr.Name)) || inner.Found([]byte(hdr.Linkname)) {
			return hdr.Name, true, nil
		}
		inner.Reset()
		hit, err := found(inner, tr, c.s.buf)
		if err != nil || hit {
			return hdr.Name, hit, err
		}
	}
}
