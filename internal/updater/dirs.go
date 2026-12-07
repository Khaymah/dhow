package updater

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

const (
	privateDirMode   = 0o700
	privateDirDenied = 0o077
)

func checkOwnedDir(path string, owners []uint32, denied fs.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: %s is a link or not a directory", ErrUnsafeDir, path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !slices.Contains(owners, stat.Uid) {
		return fmt.Errorf("%w: %s belongs to another user", ErrUnsafeDir, path)
	}
	if info.Mode().Perm()&denied != 0 {
		return fmt.Errorf("%w: %s has the mode %o", ErrUnsafeDir, path, info.Mode().Perm())
	}
	return nil
}

func checkAncestors(path string, owner uint32, trustFrom string) error {
	cur, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	stop := ""
	if trustFrom != "" {
		if stop, err = filepath.EvalSymlinks(trustFrom); err != nil {
			return err
		}
	}
	for cur != stop {
		if err := checkOwnedDir(cur, []uint32{owner}, writableByOthers); err != nil {
			return err
		}
		next := filepath.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	return nil
}

func verifyPrivateDir(path string, owner uint32, trustFrom string) error {
	if err := checkAncestors(path, owner, trustFrom); err != nil {
		return err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(path, privateDirMode); err != nil {
			return err
		}
	}
	return checkOwnedDir(path, []uint32{owner}, privateDirDenied)
}
