package updater

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const (
	writableByOthers = 0o022
	tempNameBytes    = 8
	tempPrefix       = ".tmp-"
	fileMode         = 0o600
)

func readOwned(path string, limit int64, uid uint32) (data []byte, err error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0) //nolint:gosec // The path is a fixed location chosen by the installer, and the file is only parsed.
	if errors.Is(err, syscall.ELOOP) {
		return nil, ErrSymlink
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !info.Mode().IsRegular():
		return nil, ErrNotRegular
	case !ok || stat.Uid != uid:
		return nil, ErrWrongOwner
	case info.Mode().Perm()&writableByOthers != 0:
		return nil, ErrWritableByAll
	case info.Size() > limit:
		return nil, fmt.Errorf("%w: %d bytes", ErrTooLarge, info.Size())
	}
	data, err = io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrTooLarge, limit)
	}
	return data, nil
}

func writeAtomic(dir, name string, data []byte, perm os.FileMode) error {
	tmp, err := createTemp(dir, perm)
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if werr == nil {
		werr = tmp.Sync()
	}
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return syncDir(dir)
}

func createTemp(dir string, perm os.FileMode) (*os.File, error) {
	var suffix [tempNameBytes]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, tempPrefix+hex.EncodeToString(suffix[:]))
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, perm) //nolint:gosec // The name is random and the file is created exclusively, so it cannot be a link planted in advance.
}

func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // The directory is one of the fixed update directories.
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // The path is a binary the updater itself staged, installed or found through systemd.
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
