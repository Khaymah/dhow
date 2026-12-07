package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

const (
	stderrKeepBytes = 16384
	stderrLineBytes = 300
	pgDumpDefault   = "pg_dump"
	pgRestoreCmd    = "pg_restore"
)

var reSqlState = regexp.MustCompile(`SQLSTATE[ :]+([0-9A-Z]{5})`)

var (
	errPgTool     = errors.New("the PostgreSQL tool failed")
	errDatabaseDB = errors.New("the database address is not a postgres URL")
	errPgPassword = errors.New("the database address carries a password in its query; put it in the user part of the URL, so it never reaches the argument list")
)

type stderrTail struct{ data []byte }

func (s *stderrTail) Write(p []byte) (int, error) {
	if room := stderrKeepBytes - len(s.data); room > 0 {
		s.data = append(s.data, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

type pgTarget struct {
	dbname   string
	password string
}

func newPgTarget(databaseURL string) (pgTarget, error) {
	u, err := url.Parse(databaseURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return pgTarget{}, errDatabaseDB
	}
	for name := range u.Query() {
		if lower := strings.ToLower(name); lower == "password" || lower == "sslpassword" {
			return pgTarget{}, errPgPassword
		}
	}
	password, _ := u.User.Password()
	if u.User != nil {
		u.User = url.User(u.User.Username())
	}
	return pgTarget{dbname: u.String(), password: password}, nil
}

func pgToolArgv(flagValue, fallback string) ([]string, error) {
	if strings.TrimSpace(flagValue) == "" {
		return []string{fallback}, nil
	}
	argv := strings.Fields(flagValue)
	if strings.ContainsRune(flagValue, 0) {
		return nil, errPgTool
	}
	return argv, nil
}

func (t pgTarget) run(ctx context.Context, tool []string, args []string, stdin, stdout *os.File) error {
	argv := append(append([]string{}, tool[1:]...), args...)
	cmd := exec.CommandContext(ctx, tool[0], argv...) //nolint:gosec // The tool is the operator's own command and every other value is built here, with no shell.
	cmd.Env = config.BackupChildEnv(t.password, tool[0])
	if stdin != nil {
		cmd.Stdin = stdin
	}
	if stdout != nil {
		cmd.Stdout = stdout
	}
	var tail stderrTail
	cmd.Stderr = &tail
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s: %w: %s", errPgTool, tool[len(tool)-1], err, surfaced(tool[len(tool)-1], string(tail.data)))
	}
	return nil
}

func (t pgTarget) dumpArgs() []string {
	return []string{"--format=custom", "--no-owner", "--no-privileges", "--dbname=" + t.dbname}
}

func (t pgTarget) restoreArgs() []string {
	return []string{"--no-owner", "--no-privileges", "--exit-on-error", "--single-transaction", "--dbname=" + t.dbname}
}

func (t pgTarget) dump(ctx context.Context, tool []string, dest *os.File) error {
	return t.run(ctx, tool, t.dumpArgs(), nil, dest)
}

func (t pgTarget) restore(ctx context.Context, tool []string, src *os.File) error {
	return t.run(ctx, tool, t.restoreArgs(), src, nil)
}

func (t pgTarget) list(ctx context.Context, tool []string, src *os.File) error {
	return t.run(ctx, tool, []string{"--list"}, src, nil)
}

func surfaced(tool, raw string) string {
	if tool == pgRestoreCmd {
		return restoreClass(raw) + "; the output of pg_restore is not printed because it can contain row data"
	}
	var keep []string
	for line := range strings.SplitSeq(raw, "\n") {
		text := strings.TrimSpace(line)
		if strings.HasPrefix(text, "pg_dump: error:") || strings.HasPrefix(text, "pg_dump: warning:") {
			keep = append(keep, text[:min(len(text), stderrLineBytes)])
		}
	}
	return strings.Join(keep, " | ")
}

func restoreClass(raw string) string {
	var classes []string
	if m := reSqlState.FindStringSubmatch(raw); m != nil {
		classes = append(classes, "SQLSTATE "+m[1])
	}
	lower := strings.ToLower(raw)
	for _, c := range []struct{ needle, class string }{
		{"could not connect", "could not connect to the database"},
		{"connection to server", "could not connect to the database"},
		{"authentication failed", "authentication failed"},
		{"permission denied", "permission denied"},
		{"unsupported version", "the dump is from a newer tool version"},
	} {
		if strings.Contains(lower, c.needle) && !slices.Contains(classes, c.class) {
			classes = append(classes, c.class)
		}
	}
	if len(classes) == 0 {
		return "no error class could be read"
	}
	return strings.Join(classes, ", ")
}
