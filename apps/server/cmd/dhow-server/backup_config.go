package main

import (
	"archive/tar"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/backup"
)

const (
	minRootDepth    = 2
	permBits        = fs.FileMode(0o777)
	dirDefaultPerm  = 0o700
	restoreTempName = ".dhow-restore-tmp-"
)

var (
	errConfigPath        = errors.New("a config path is not usable")
	errConfigSize        = errors.New("the config paths are larger than the limit; pass only the directories that hold the settings and the secrets")
	errConfigEntry       = errors.New("a config path holds something other than files and directories")
	errConfigExists      = errors.New("a file that the backup would restore already exists; add --force and the confirmation to replace it")
	errConfigWhere       = errors.New("say where the config files go: --config-target DIR, or --in-place to write them to the paths the backup was taken from")
	errConfigDestination = errors.New("a config destination is not allowed")
	errConfigName        = errors.New("the backup holds a config entry that is not valid")
)

type configEntry struct {
	name string
	abs  string
	dir  bool
	mode fs.FileMode
	size int64
}

func resolveConfigRoots(paths []string) ([]backup.ConfigRoot, error) {
	if len(paths) == 0 {
		paths = []string{config.DefaultBackupConfigDir}
	}
	roots := make([]backup.ConfigRoot, 0, len(paths))
	for i, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil || strings.ContainsRune(p, 0) {
			return nil, fmt.Errorf("%w: %q", errConfigPath, p)
		}
		if len(strings.Split(strings.Trim(abs, "/"), "/")) < minRootDepth {
			return nil, fmt.Errorf("%w: %s is too close to the root of the disk", errConfigPath, abs)
		}
		info, err := os.Lstat(abs)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errConfigPath, err)
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %s is not a file or a directory", errConfigPath, abs)
		}
		roots = append(roots, backup.ConfigRoot{Name: "c" + strconv.Itoa(i), SourcePath: abs, Directory: info.IsDir()})
	}
	for _, a := range roots {
		for _, b := range roots {
			if a.Name != b.Name && within(a.SourcePath, b.SourcePath) {
				return nil, fmt.Errorf("%w: %s is inside %s", errConfigPath, a.SourcePath, b.SourcePath)
			}
		}
	}
	return roots, nil
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func entryNameFor(roots []backup.ConfigRoot, file string) (string, bool) {
	for _, r := range roots {
		if !r.Directory && r.SourcePath == file {
			return r.Name, true
		}
		if r.Directory && within(file, r.SourcePath) {
			rel, err := filepath.Rel(r.SourcePath, file)
			if err == nil && rel != "." {
				return r.Name + "/" + filepath.ToSlash(rel), true
			}
		}
	}
	return "", false
}

func scanConfig(roots []backup.ConfigRoot) ([]configEntry, int64, error) {
	var entries []configEntry
	var total int64
	for _, r := range roots {
		err := filepath.WalkDir(r.SourcePath, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				return fmt.Errorf("%w: %s", errConfigEntry, p)
			}
			name := r.Name
			if p != r.SourcePath {
				rel, relErr := filepath.Rel(r.SourcePath, p)
				if relErr != nil {
					return relErr
				}
				name += "/" + filepath.ToSlash(rel)
			}
			entries = append(entries, configEntry{name: name, abs: p, dir: info.IsDir(), mode: info.Mode() & permBits, size: info.Size()})
			total += info.Size()
			if total > config.BackupMaxConfigBytes || len(entries) > config.BackupMaxConfigEntries {
				return errConfigSize
			}
			return nil
		})
		if err != nil {
			return nil, 0, err
		}
	}
	return entries, total, nil
}

func writeConfigTar(w io.Writer, entries []configEntry) error {
	tw := tar.NewWriter(w)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: int64(e.mode), Typeflag: tar.TypeReg, Size: e.size}
		if e.dir {
			hdr.Name, hdr.Typeflag, hdr.Size = e.name+"/", tar.TypeDir, 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return fmt.Errorf("write a config header: %w", err)
		}
		if e.dir {
			continue
		}
		if err := copyConfigFile(tw, e); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("finish the config archive: %w", err)
	}
	return nil
}

func copyConfigFile(w io.Writer, e configEntry) (retErr error) {
	f, err := os.OpenFile(e.abs, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("read %s: %w", e.abs, err)
	}
	defer func() { retErr = errors.Join(retErr, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("read %s: %w", e.abs, err)
	}
	if !info.Mode().IsRegular() || info.Size() != e.size {
		return fmt.Errorf("%w: %s changed while it was read", errConfigEntry, e.abs)
	}
	n, err := io.Copy(w, io.LimitReader(f, e.size))
	if err != nil || n != e.size {
		return fmt.Errorf("read %s: %w", e.abs, errors.Join(err, io.ErrUnexpectedEOF))
	}
	return nil
}

type restoreItem struct {
	header *tar.Header
	base   string
	rel    string
	root   backup.ConfigRoot
}

func destinationOf(r backup.ConfigRoot, target string) string {
	if target == "" {
		return r.SourcePath
	}
	return filepath.Join(target, r.Name)
}

func restoreItemFor(roots []backup.ConfigRoot, target string, h *tar.Header) (restoreItem, error) {
	name := strings.TrimSuffix(h.Name, "/")
	if name == "" || strings.ContainsRune(name, 0) || strings.Contains(name, "\\") || path.Clean(name) != name || path.IsAbs(name) {
		return restoreItem{}, fmt.Errorf("%w: %q", errConfigName, h.Name)
	}
	rootName, rel, _ := strings.Cut(name, "/")
	i := slices.IndexFunc(roots, func(r backup.ConfigRoot) bool { return r.Name == rootName })
	if i < 0 || h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir || (h.Typeflag == tar.TypeDir) != (h.Name != name) {
		return restoreItem{}, fmt.Errorf("%w: %q", errConfigName, h.Name)
	}
	root := roots[i]
	dest := destinationOf(root, target)
	if !root.Directory {
		if rel != "" || h.Typeflag != tar.TypeReg {
			return restoreItem{}, fmt.Errorf("%w: %q", errConfigName, h.Name)
		}
		return restoreItem{header: h, base: filepath.Dir(dest), rel: filepath.Base(dest), root: root}, nil
	}
	return restoreItem{header: h, base: dest, rel: rel, root: root}, nil
}

func planConfigRestore(f *os.File, roots []backup.ConfigRoot, target string) ([]restoreItem, []string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, fmt.Errorf("read the config archive: %w", err)
	}
	tr := tar.NewReader(f)
	var items []restoreItem
	var overwrites []string
	probed := map[string]bool{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return items, overwrites, nil
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read the config archive: %w", err)
		}
		item, err := restoreItemFor(roots, target, h)
		if err != nil {
			return nil, nil, err
		}
		if len(items) >= config.BackupMaxConfigEntries {
			return nil, nil, errConfigSize
		}
		overwrite, err := preflightItem(item, probed)
		if err != nil {
			return nil, nil, err
		}
		if overwrite != "" {
			overwrites = append(overwrites, overwrite)
		}
		items = append(items, item)
	}
}

func applyConfigRestore(f *os.File, items []restoreItem) ([]string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("read the config archive: %w", err)
	}
	tr := tar.NewReader(f)
	var written []string
	for _, item := range items {
		if _, err := tr.Next(); err != nil {
			return written, fmt.Errorf("read the config archive: %w", err)
		}
		if err := applyItem(tr, item); err != nil {
			return written, err
		}
		if item.header.Typeflag == tar.TypeReg {
			written = append(written, filepath.Join(item.base, item.rel))
		}
	}
	return written, nil
}

func applyItem(r io.Reader, item restoreItem) (retErr error) {
	if err := ensureBase(item.base); err != nil {
		return err
	}
	root, err := os.OpenRoot(item.base)
	if err != nil {
		return fmt.Errorf("open %s: %w", item.base, err)
	}
	defer func() { retErr = errors.Join(retErr, root.Close()) }()
	perm := fs.FileMode(item.header.Mode) & permBits //nolint:gosec // Only the permission bits are kept.
	if item.header.Typeflag == tar.TypeDir {
		if item.rel == "" {
			return root.Chmod(".", perm)
		}
		if err := root.MkdirAll(item.rel, dirDefaultPerm); err != nil {
			return fmt.Errorf("create %s: %w", item.rel, err)
		}
		return root.Chmod(item.rel, perm)
	}
	if dir := path.Dir(item.rel); dir != "." {
		if err := root.MkdirAll(dir, dirDefaultPerm); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return writeRestored(root, r, item.rel, perm, item.header.Size)
}

func writeRestored(root *os.Root, r io.Reader, rel string, perm fs.FileMode, size int64) (retErr error) {
	tmp := rel + restoreTempName + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, backupFilePerm)
	if err != nil {
		return fmt.Errorf("create %s: %w", rel, err)
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, root.Remove(tmp))
		}
	}()
	n, copyErr := io.Copy(f, io.LimitReader(r, size))
	if copyErr == nil && n != size {
		copyErr = io.ErrUnexpectedEOF
	}
	if err := errors.Join(copyErr, f.Chmod(perm), f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("write %s: %w", rel, err)
	}
	if err := root.Rename(tmp, rel); err != nil {
		return fmt.Errorf("replace %s: %w", rel, err)
	}
	return nil
}
