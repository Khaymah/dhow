package updater

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

const lockDirMode = 0o700

type FileLocker struct {
	Path string
}

func (l FileLocker) Lock(ctx context.Context) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(l.Path), lockDirMode); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(l.Path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, fileMode)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		closeErr := f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.Join(ErrBusy, closeErr)
		}
		return nil, errors.Join(err, closeErr)
	}
	return f.Close, nil
}
