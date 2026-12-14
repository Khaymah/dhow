package executor

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
)

const scanBuffer = 32 << 10

func (a *attempt) secretIn(path string) (string, bool, error) {
	sc := &innerScan{
		finder: a.scan.Finder, dir: a.dir, say: func(format string, args ...any) { a.pipe.Systemf(nil, format, args...) },
		hide: a.masker.MaskString, buf: make([]byte, scanBuffer), left: config.ScanTotalInnerBytes,
	}
	defer sc.flush()
	return sc.packed(path)
}

func (s *innerScan) packed(path string) (string, bool, error) {
	finder := s.finder()
	if finder.Empty() {
		return "", false, nil
	}
	f, err := os.Open(path) //nolint:gosec // The packed file in the attempt directory of this runner.
	if err != nil {
		return "", false, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		finder.Reset()
		if finder.Found([]byte(hdr.Name)) || finder.Found([]byte(hdr.Linkname)) {
			return hdr.Name, true, nil
		}
		finder.Reset()
		name, hit, err := s.entry(finder, tr, hdr)
		if errors.Is(err, ErrScanLimit) {
			s.say("dhow: ARTIFACT_UPLOAD_FAILED: %q is too large, too compressed or has too many entries to check for secrets", s.hide(hdr.Name))
		}
		if err != nil {
			return "", false, err
		}
		if hit {
			return name, true, nil
		}
	}
}

type matcher interface{ Found(p []byte) bool }

func found(f matcher, r io.Reader, buf []byte) (bool, error) {
	for {
		n, err := r.Read(buf)
		if n > 0 && f.Found(buf[:n]) {
			return true, nil
		}
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
}
