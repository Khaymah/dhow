package updater

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
)

const maxOutputBytes = 64 << 10

type Command struct {
	Name    string
	Args    []string
	Env     []string
	Dir     string
	User    string
	Inherit []*os.File
}

type Runner interface {
	Run(ctx context.Context, c Command) ([]byte, error)
}

type ExecRunner struct {
	Stderr io.Writer
}

type capWriter struct {
	buf   bytes.Buffer
	limit int
}

func (w *capWriter) Write(p []byte) (int, error) {
	if room := w.limit - w.buf.Len(); room > 0 {
		w.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (r ExecRunner) Run(ctx context.Context, c Command) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...) //nolint:gosec // The name and arguments are built by the updater; no shell is involved.
	cmd.Env = append(cmd.Environ(), c.Env...)
	cmd.Dir = c.Dir
	cmd.Stderr = r.Stderr
	cmd.ExtraFiles = c.Inherit
	out := &capWriter{limit: maxOutputBytes}
	cmd.Stdout = out
	if c.User != "" {
		cred, err := credentialFor(c.User)
		if err != nil {
			return nil, err
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
	}
	if err := cmd.Run(); err != nil {
		return out.buf.Bytes(), fmt.Errorf("%s %s: %w", c.Name, firstArg(c.Args), err)
	}
	return out.buf.Bytes(), nil
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func credentialFor(name string) (*syscall.Credential, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return nil, fmt.Errorf("find the user %s: %w", name, err)
	}
	uid, uidErr := strconv.ParseUint(u.Uid, 10, 32)
	gid, gidErr := strconv.ParseUint(u.Gid, 10, 32)
	if err := errors.Join(uidErr, gidErr); err != nil {
		return nil, fmt.Errorf("the user %s has no numeric ids: %w", name, err)
	}
	return &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}, nil
}
