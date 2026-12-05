package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

const (
	staleStagingAge      = 24 * time.Hour
	workDirForbiddenBits = fs.FileMode(0o077)
)

var errWorkDir = errors.New("the work or output directory is not private")

var (
	reStagingName = regexp.MustCompile(`^\.staging-[0-9]+$`)
	reHalfBackup  = regexp.MustCompile(`^dhow-backup-[A-Za-z0-9._-]+-\d{8}T\d{6}Z\.dhowbak` + regexp.QuoteMeta(partialSuffix) + `$`)
)

func sweepStaging(host backupHost, dir string) error {
	entries, err := os.ReadDir(dir)
	l := &lines{w: host.Out}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		l.printf("Warning: could not look for old staging directories in %s: %v", dir, err)
		return l.err
	}
	for _, e := range entries {
		staging := e.IsDir() && reStagingName.MatchString(e.Name())
		half := e.Type().IsRegular() && reHalfBackup.MatchString(e.Name())
		if !staging && !half {
			continue
		}
		info, err := e.Info()
		if err != nil || host.Now().Sub(info.ModTime()) < staleStagingAge {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if staging {
			err = os.RemoveAll(path) //nolint:gosec // Only a directory of this tool, matched by name and age, in the directory the operator chose.
		} else {
			err = os.Remove(path) //nolint:gosec // Only a regular file of this tool, matched by name and age, in the directory the operator chose.
		}
		if err != nil {
			l.printf("Warning: %v", errors.Join(errors.New("could not remove an old unfinished file"), err))
			continue
		}
		l.printf("Removed an old unfinished file: %s", e.Name())
	}
	return l.err
}

func checkWorkDir(dir string, mayBeMissing bool) error {
	info, err := os.Lstat(dir) //nolint:gosec // The directory is the one the operator chose, and the next checks refuse anything but a private directory of this user.
	if mayBeMissing && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check the private directory: %w", err)
	}
	if !info.IsDir() || info.Mode().Perm()&workDirForbiddenBits != 0 {
		return fmt.Errorf("%w: %s must be a directory that only its owner can open (mode 0700)", errWorkDir, dir)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("%w: %s must belong to the user that runs this command", errWorkDir, dir)
	}
	return nil
}
