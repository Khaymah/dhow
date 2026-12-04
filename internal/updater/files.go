package updater

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	PreviousPrefix = "dhow-server-"
	binaryMode     = 0o755
	stageDirMode   = 0o755
)

type DiskFiles struct {
	StageDir    string
	PreviousDir string
}

func (d DiskFiles) FreeBytes() (uint64, error) {
	if err := os.MkdirAll(d.StageDir, stageDirMode); err != nil {
		return 0, err
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(d.StageDir, &st); err != nil {
		return 0, fmt.Errorf("read the free space of %s: %w", d.StageDir, err)
	}
	return st.Bavail * uint64(max(st.Bsize, 0)), nil
}

func (d DiskFiles) Stage(name string, data []byte) (string, error) {
	if name == "" || filepath.Base(name) != name || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("%q is not a file name for the stage directory", name)
	}
	if err := os.MkdirAll(d.StageDir, stageDirMode); err != nil {
		return "", err
	}
	if err := writeAtomic(d.StageDir, name, data, binaryMode); err != nil {
		return "", err
	}
	return filepath.Join(d.StageDir, name), nil
}

func (d DiskFiles) ClearStage() error {
	if err := os.RemoveAll(d.StageDir); err != nil {
		return err
	}
	return syncDir(filepath.Dir(d.StageDir))
}

func (d DiskFiles) Hash(path string) (string, error) { return hashFile(path) }

func (d DiskFiles) SavePrevious(installed, version string) (string, error) {
	if _, err := updatefeed.CompareVersions(version, version); err != nil {
		return "", err
	}
	if err := os.MkdirAll(d.PreviousDir, stateDirMode); err != nil {
		return "", err
	}
	dst := filepath.Join(d.PreviousDir, PreviousPrefix+version)
	if err := copyAtomic(installed, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func (d DiskFiles) Install(src, dst string) error { return copyAtomic(src, dst) }

func (d DiskFiles) PrunePrevious(olderThan time.Time, keep string) error {
	entries, err := os.ReadDir(d.PreviousDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		path := filepath.Join(d.PreviousDir, e.Name())
		info, err := e.Info()
		if err != nil || !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), PreviousPrefix) || path == keep || !info.ModTime().Before(olderThan) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return syncDir(d.PreviousDir)
}

func copyAtomic(src, dst string) (err error) {
	in, err := os.Open(src) //nolint:gosec // The source is a binary the updater staged or saved itself.
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	dir := filepath.Dir(dst)
	tmp, err := createTemp(dir, binaryMode)
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, in)
	if err == nil {
		err = tmp.Chmod(binaryMode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return syncDir(dir)
}
