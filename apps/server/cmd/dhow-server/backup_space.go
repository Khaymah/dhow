package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func freeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(nearestExisting(path), &st); err != nil {
		return 0, fmt.Errorf("read the free space of %s: %w", path, err)
	}
	return st.Bavail * uint64(st.Bsize), nil //nolint:gosec // Free blocks and the block size are never negative.
}

func nearestExisting(path string) string {
	for {
		if _, err := os.Stat(path); err == nil { //nolint:gosec // The operator chose the output directory.
			return path
		}
		parent := filepath.Dir(path)
		if parent == path {
			return path
		}
		path = parent
	}
}

func requireSpace(host backupHost, dir string, need uint64) error {
	free, err := host.FreeBytes(dir)
	if err != nil {
		return err
	}
	if free < need {
		return fmt.Errorf("%w: %s has %d bytes free and the command needs %d", errNoSpace, dir, free, need)
	}
	return nil
}

func createNeed(databaseBytes, configBytes int64) uint64 {
	return 2*uint64(max(databaseBytes, 0)+max(configBytes, 0)) + config.BackupSpaceMargin
}
