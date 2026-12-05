package updater

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	PreviousPrefix   = "dhow-server-"
	keptBackupPrefix = "dhow-backup-"
	DryRunBinary     = "dhow-server"
	DryRunWorkDir    = "work"
	binaryMode       = 0o755
	dryRunDirMode    = 0o755
	dryRunBackupMode = 0o640
	backupMode       = 0o600
)

type DiskFiles struct {
	StateDir    string
	StageDir    string
	PreviousDir string
	DryRunDir   string
	BinaryPath  string
	OwnUID      uint32
	DryRunUID   uint32
	DryRunGID   uint32
	TrustFrom   string
}

func (d DiskFiles) Verify() error {
	if err := verifyPrivateDir(d.StateDir, d.OwnUID, d.TrustFrom); err != nil {
		return err
	}
	if err := checkAncestors(d.BinaryPath, d.OwnUID, d.TrustFrom); err != nil {
		return err
	}
	return checkOwnedDir(filepath.Dir(d.BinaryPath), []uint32{d.OwnUID}, writableByOthers)
}

func (d DiskFiles) FreeBytes() (uint64, error) {
	if err := os.MkdirAll(d.StageDir, privateDirMode); err != nil {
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
	if err := os.MkdirAll(d.StageDir, privateDirMode); err != nil {
		return "", err
	}
	root, err := openRoot(d.StageDir)
	if err != nil {
		return "", err
	}
	if err := errors.Join(writeAtomic(root, name, data, binaryMode), root.Close()); err != nil {
		return "", err
	}
	return filepath.Join(d.StageDir, name), nil
}

func (d DiskFiles) ClearStage() error {
	return errors.Join(os.RemoveAll(d.StageDir), syncDir(filepath.Dir(d.StageDir)), emptyDir(d.DryRunDir))
}

func (d DiskFiles) PrepareDryRun(binary, backup string) (workDir, binaryOut, backupOut string, err error) {
	if err := checkAncestors(d.DryRunDir, d.OwnUID, d.TrustFrom); err != nil {
		return "", "", "", err
	}
	if err := d.claimDryRunDir(); err != nil {
		return "", "", "", err
	}
	if err := emptyDir(d.DryRunDir); err != nil {
		return "", "", "", err
	}
	if err := d.claimDryRunDir(); err != nil {
		return "", "", "", err
	}
	workDir = filepath.Join(d.DryRunDir, DryRunWorkDir)
	binaryOut = filepath.Join(d.DryRunDir, DryRunBinary)
	backupOut = filepath.Join(d.DryRunDir, filepath.Base(backup))
	jobs := []error{copyAtomic(binary, binaryOut, binaryMode), copyAtomic(backup, backupOut, dryRunBackupMode), os.Mkdir(workDir, privateDirMode)}
	if err := errors.Join(jobs...); err != nil {
		return "", "", "", err
	}
	owners := []error{os.Lchown(backupOut, int(d.OwnUID), int(d.DryRunGID)), os.Lchown(workDir, int(d.DryRunUID), int(d.DryRunGID))}
	if err := errors.Join(owners...); err != nil {
		return "", "", "", err
	}
	return workDir, binaryOut, backupOut, nil
}

func (d DiskFiles) claimDryRunDir() error {
	info, err := os.Lstat(d.DryRunDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.Mkdir(d.DryRunDir, privateDirMode); err != nil {
			return err
		}
	case err != nil:
		return err
	case !info.IsDir():
		if err := os.RemoveAll(d.DryRunDir); err != nil {
			return err
		}
		if err := os.Mkdir(d.DryRunDir, privateDirMode); err != nil {
			return err
		}
	}
	if err := os.Lchown(d.DryRunDir, int(d.OwnUID), -1); err != nil {
		return err
	}
	return os.Chmod(d.DryRunDir, dryRunDirMode)
}

func (d DiskFiles) Hash(path string) (string, error) { return hashFile(path) }

func (d DiskFiles) SavePrevious(installed, version string) (string, error) {
	if _, err := updatefeed.CompareVersions(version, version); err != nil {
		return "", err
	}
	if err := os.MkdirAll(d.PreviousDir, privateDirMode); err != nil {
		return "", err
	}
	dst := filepath.Join(d.PreviousDir, PreviousPrefix+version)
	if err := copyAtomic(installed, dst, binaryMode); err != nil {
		return "", err
	}
	return dst, nil
}

func (d DiskFiles) KeepBackup(path string) (string, error) {
	if err := os.MkdirAll(d.PreviousDir, privateDirMode); err != nil {
		return "", err
	}
	dst := filepath.Join(d.PreviousDir, filepath.Base(path))
	if path == dst {
		return dst, nil
	}
	err := os.Link(path, dst)
	switch {
	case err == nil || errors.Is(err, fs.ErrExist):
		return dst, syncDir(d.PreviousDir)
	case errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	return dst, copyAtomic(path, dst, backupMode)
}

func (d DiskFiles) Install(src, dst string) error { return copyAtomic(src, dst, binaryMode) }

func (d DiskFiles) PrunePrevious(olderThan time.Time, keep ...string) error {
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
		ours := strings.HasPrefix(e.Name(), PreviousPrefix) || strings.HasPrefix(e.Name(), keptBackupPrefix)
		if err != nil || !e.Type().IsRegular() || !ours || slices.Contains(keep, path) || !info.ModTime().Before(olderThan) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return syncDir(d.PreviousDir)
}

func copyAtomic(src, dst string, perm os.FileMode) (err error) {
	in, err := os.Open(src) //nolint:gosec // The source is a binary or backup the updater staged or saved itself.
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	dir := filepath.Dir(dst)
	tmp, err := createTemp(dir, perm)
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, in)
	if err == nil {
		err = tmp.Chmod(perm)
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

func emptyDir(dir string) error {
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.Mode()&os.ModeSymlink != 0 || !info.IsDir():
		return os.RemoveAll(dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return syncDir(dir)
}
