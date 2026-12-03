package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	"github.com/Khaymah/dhow/internal/backup"
)

var (
	errTooLarge     = errors.New("BACKUP_TOO_LARGE: the backup would be larger than the limit; nothing was written")
	errPruneFailed  = errors.New("BACKUP_PRUNE_FAILED: the new backup was written, but an old one could not be removed")
	errNewBackupBad = errors.New("the backup that was just written does not verify, so no old backup was removed")
)

type backupFile struct {
	name  string
	stamp string
}

type verifyFunc func(path string) error

func requireWithinLimit(limit, estimate uint64) error {
	if limit > 0 && estimate > limit {
		return fmt.Errorf("%w: the database and the config files hold about %d bytes and %s is %d; raise the limit or remove data", errTooLarge, estimate, config.EnvBackupMaxBytes, limit)
	}
	return nil
}

func requireFileWithinLimit(path string, limit uint64) error {
	if limit == 0 {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("read the size of the new backup: %w", err)
	}
	if size := uint64(max(info.Size(), 0)); size > limit {
		return errors.Join(
			fmt.Errorf("%w: the file is %d bytes and %s is %d; the file was removed and no old backup was removed", errTooLarge, size, config.EnvBackupMaxBytes, limit),
			os.Remove(path),
		)
	}
	return nil
}

func listBackupFiles(dir string) ([]backupFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var files []backupFile
	for _, e := range entries {
		if m := reBackupName.FindStringSubmatch(e.Name()); m != nil && e.Type().IsRegular() {
			files = append(files, backupFile{name: e.Name(), stamp: m[2]})
		}
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].stamp != files[j].stamp {
			return files[i].stamp > files[j].stamp
		}
		return files[i].name > files[j].name
	})
	return files, nil
}

func verifyWithKey(ctx context.Context, key []byte) verifyFunc {
	return func(path string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := verifyBackupFile(ctx, path, key)
		return err
	}
}

func pruneBackups(ctx context.Context, host backupHost, dir string, keep int, newest string, verify verifyFunc) error {
	l := &lines{w: host.Out}
	if err := verify(filepath.Join(dir, newest)); err != nil {
		return fmt.Errorf("%w: %w", errNewBackupBad, err)
	}
	files, err := listBackupFiles(dir)
	if err != nil {
		return errors.Join(errPruneFailed, err)
	}
	good := 0
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return errors.Join(errPruneFailed, err)
		}
		if f.name != newest {
			if err := verify(filepath.Join(dir, f.name)); err != nil {
				l.printf("Kept %s: it did not verify (%s), so it does not count as a good backup", f.name, codeOrUnreadable(err))
				continue
			}
		}
		good++
		if good <= keep || f.name == newest {
			continue
		}
		if err := os.Remove(filepath.Join(dir, f.name)); err != nil { //nolint:gosec // The name matched the backup file name pattern in the directory the operator chose.
			return errors.Join(errPruneFailed, fmt.Errorf("remove %s: %w", f.name, err))
		}
		l.printf("Removed old backup: %s", f.name)
	}
	if err := syncDirectory(dir); err != nil {
		return errors.Join(errPruneFailed, err)
	}
	l.printf("Kept the newest %d good backups in %s", min(good, keep), dir)
	return l.err
}

func codeOrUnreadable(err error) string {
	if code := backup.CodeOf(err); code != "" {
		return code
	}
	var ringErr *keys.Error
	if errors.As(err, &ringErr) {
		return ringErr.Code
	}
	return "unreadable"
}
