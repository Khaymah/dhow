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
	DryRunKeyName    = "backup-key"
	DryRunURLName    = "database-url"
	DryRunAdminName  = "admin-url"
	binaryMode       = 0o755
	dryRunBinaryMode = 0o700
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

	KeyFile      string
	AdminURLFile string
	DatabaseURL  string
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
	if err := emptyDir(d.DryRunDir); err != nil {
		return "", "", "", err
	}
	if err := os.Mkdir(d.DryRunDir, privateDirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", "", "", err
	}
	binaryOut = filepath.Join(d.DryRunDir, DryRunBinary)
	backupOut = filepath.Join(d.DryRunDir, filepath.Base(backup))
	copied := []string{binaryOut, backupOut}
	jobs := []error{copyAtomic(binary, binaryOut, dryRunBinaryMode), copyAtomic(backup, backupOut, backupMode)}
	if d.KeyFile != "" {
		keyOut := filepath.Join(d.DryRunDir, DryRunKeyName)
		copied, jobs = append(copied, keyOut), append(jobs, copyAtomic(d.KeyFile, keyOut, backupMode))
	}
	if d.AdminURLFile != "" {
		adminOut := filepath.Join(d.DryRunDir, DryRunAdminName)
		copied, jobs = append(copied, adminOut), append(jobs, copyAtomic(d.AdminURLFile, adminOut, backupMode))
	}
	if d.DatabaseURL != "" {
		urlOut := filepath.Join(d.DryRunDir, DryRunURLName)
		copied, jobs = append(copied, urlOut), append(jobs, writeFileAtomic(urlOut, []byte(d.DatabaseURL+"\n"), backupMode))
	}
	if err := errors.Join(jobs...); err != nil {
		return "", "", "", err
	}
	for _, path := range append(copied, d.DryRunDir) {
		if err := os.Lchown(path, int(d.DryRunUID), int(d.DryRunGID)); err != nil {
			return "", "", "", err
		}
	}
	return d.DryRunDir, binaryOut, backupOut, nil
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

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	root, err := openRoot(filepath.Dir(dst))
	if err != nil {
		return err
	}
	return errors.Join(writeAtomic(root, filepath.Base(dst), data, perm), root.Close())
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
