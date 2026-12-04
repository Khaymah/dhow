package main

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	selfStatus = "/proc/self/status"
	selfExe    = "/proc/self/exe"
)

func dropNewPrivileges() error {
	status, err := os.ReadFile(selfStatus)
	if err != nil {
		return fmt.Errorf("read %s: %w", selfStatus, err)
	}
	if noNewPrivsOn(status) {
		return nil
	}
	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		runtime.UnlockOSThread()
		return fmt.Errorf("turn on no_new_privs: %w", err)
	}
	if err := syscall.Exec(selfExe, os.Args, os.Environ()); err != nil { //nolint:gosec // The process starts itself again so that every thread has no_new_privs.
		runtime.UnlockOSThread()
		return fmt.Errorf("start again with no_new_privs: %w", err)
	}
	return nil
}

func noNewPrivsOn(status []byte) bool {
	for line := range bytes.SplitSeq(status, []byte("\n")) {
		if value, ok := bytes.CutPrefix(line, []byte("NoNewPrivs:")); ok {
			return string(bytes.TrimSpace(value)) == "1"
		}
	}
	return false
}
