package main

import (
	"archive/tar"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaymah/dhow/internal/backup"
)

const writeProbeName = ".dhow-write-probe-"

var errConfigConflict = errors.New("a config destination clashes with what is already on the disk")

func allowedInPlaceRoots(host backupHost, opts backupOptions) ([]string, error) {
	all := append([]string{host.ConfigDir}, opts.InPlaceRoots...)
	allowed := make([]string, 0, len(all))
	for _, p := range all {
		abs, err := filepath.Abs(p)
		if err != nil || !filepath.IsAbs(p) || strings.ContainsRune(p, 0) || len(strings.Split(strings.Trim(abs, "/"), "/")) < minRootDepth {
			return nil, fmt.Errorf("%w: the allowed root %q is not usable", errConfigDestination, p)
		}
		allowed = append(allowed, abs)
	}
	return allowed, nil
}

func validateDestinations(roots []backup.ConfigRoot, opts backupOptions, allowed []string) ([]string, error) {
	if (opts.ConfigTarget == "") == !opts.InPlace {
		return nil, errConfigWhere
	}
	if len(opts.InPlaceRoots) > 0 && !opts.InPlace {
		return nil, errConfigWhere
	}
	var dests []string
	for _, r := range roots {
		dest, err := checkedDestination(r, opts.ConfigTarget, allowed)
		if err != nil {
			return nil, err
		}
		dests = append(dests, dest)
	}
	return dests, nil
}

func checkedDestination(r backup.ConfigRoot, target string, allowed []string) (string, error) {
	dest := destinationOf(r, target)
	abs, err := filepath.Abs(dest)
	if err != nil || abs != filepath.Clean(dest) || len(strings.Split(strings.Trim(abs, "/"), "/")) < minRootDepth {
		return "", fmt.Errorf("%w: %s", errConfigDestination, dest)
	}
	if target == "" {
		if err := checkInPlace(abs, allowed); err != nil {
			return "", err
		}
	}
	info, err := os.Lstat(abs)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: %s is a symbolic link", errConfigDestination, abs)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%w: %w", errConfigDestination, err)
	}
	return abs, nil
}

func checkInPlace(abs string, allowed []string) error {
	inside := false
	for _, a := range allowed {
		inside = inside || within(abs, a)
	}
	if !inside {
		return fmt.Errorf("%w: %s is not inside %s; name the directory with --in-place-root if the backup really belongs there",
			errConfigDestination, abs, strings.Join(allowed, " or "))
	}
	existing := nearestExisting(abs)
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return fmt.Errorf("%w: %w", errConfigDestination, err)
	}
	if resolved != filepath.Clean(existing) {
		return fmt.Errorf("%w: %s goes through a symbolic link (%s)", errConfigDestination, abs, resolved)
	}
	return nil
}

func preflightItem(item restoreItem, probed map[string]bool) (string, error) {
	if err := checkBaseTypes(item.base); err != nil {
		return "", err
	}
	if err := checkPathBelow(item.base, item.rel); err != nil {
		return "", err
	}
	dest := filepath.Join(item.base, item.rel)
	isDir := item.header.Typeflag == tar.TypeDir
	info, err := os.Lstat(dest)
	overwrite := ""
	if err == nil {
		if info.IsDir() != isDir {
			return "", fmt.Errorf("%w: %s is a %s and the backup has a %s there", errConfigConflict, dest, kindOf(info.IsDir()), kindOf(isDir))
		}
		overwrite = dest
	}
	if !probed[item.base] {
		if err := probeWritable(nearestExisting(item.base)); err != nil {
			return "", err
		}
		probed[item.base] = true
	}
	return overwrite, nil
}

func kindOf(dir bool) string {
	if dir {
		return "directory"
	}
	return "file"
}

func checkBaseTypes(base string) error {
	info, err := os.Lstat(base) //nolint:gosec // The base is a destination that the allow list and the symlink checks already accepted.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errConfigDestination, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s is a symbolic link", errConfigDestination, base)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is a file and the backup needs a directory there", errConfigConflict, base)
	}
	return nil
}

func checkPathBelow(base, rel string) error {
	cur := base
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %w", errConfigDestination, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s is a symbolic link", errConfigDestination, cur)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return fmt.Errorf("%w: %s is a file and the backup needs a directory there", errConfigConflict, cur)
		}
	}
	return nil
}

func probeWritable(dir string) error {
	f, err := os.CreateTemp(dir, writeProbeName)
	if err != nil {
		return fmt.Errorf("%w: %s cannot be written: %w", errConfigConflict, dir, err)
	}
	return errors.Join(f.Close(), os.Remove(f.Name())) //nolint:gosec // The file was created by this function in the directory that the checks already accepted.
}

func ensureBase(base string) error {
	if err := checkBaseTypes(base); err != nil {
		return err
	}
	if err := os.MkdirAll(base, dirDefaultPerm); err != nil { //nolint:gosec // The base is a destination that the allow list and the symlink checks already accepted.
		return fmt.Errorf("create %s: %w", base, err)
	}
	return checkBaseTypes(base)
}
