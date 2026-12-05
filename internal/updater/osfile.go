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
	procFdTemplate   = "/proc/self/fd/%d"
)

var ErrUnsafeDir = errors.New("a directory is not safe for the updater")

func openRoot(path string) (*os.Root, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0) //nolint:gosec // The path is one of the fixed update directories, opened without following a link.
	if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return nil, fmt.Errorf("%w: %s is a link or not a directory", ErrUnsafeDir, path)
	}
	if err != nil {
		return nil, err
	}
	root, rerr := os.OpenRoot(fmt.Sprintf(procFdTemplate, f.Fd()))
	return root, errors.Join(rerr, f.Close())
}

func readOwned(root *os.Root, name string, limit int64, uid uint32) (data []byte, err error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		if info, lerr := root.Lstat(name); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, ErrSymlink
		}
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

func randomName() (string, error) {
	var suffix [tempNameBytes]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return tempPrefix + hex.EncodeToString(suffix[:]), nil
}

func writeAtomic(root *os.Root, name string, data []byte, perm os.FileMode) error {
	tmpName, err := randomName()
	if err != nil {
		return err
	}
	tmp, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, perm)
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if werr == nil {
		werr = tmp.Chmod(perm)
	}
	if werr == nil {
		werr = tmp.Sync()
	}
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return errors.Join(err, root.Remove(tmpName))
	}
	if err := root.Rename(tmpName, name); err != nil {
		return errors.Join(err, root.Remove(tmpName))
	}
	return syncRoot(root)
}

func syncRoot(root *os.Root) error {
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func createTemp(dir string, perm os.FileMode) (*os.File, error) {
	name, err := randomName()
	if err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, perm) //nolint:gosec // The name is random and the file is created exclusively, so it cannot be a link planted in advance.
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
