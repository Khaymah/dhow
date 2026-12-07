//go:build chaos

package chaos_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	backupCommandWait = 5 * time.Minute
	backupKeyHexBytes = 32
	backupFilePattern = "*.dhowbak"
	pgToolPrefix      = "podman run --rm -i --network host --pull=never -e PGPASSWORD " + postgresImage + " "
	lastTokenSQL      = `SELECT pg_sequence_last_value('"FencingTokens"'::regclass)`
)

type backupKit struct {
	key, out, work, target string
}

func (s *stack) newBackupKit() (backupKit, error) {
	root := filepath.Join(s.work, "backup-"+randomHex(4))
	kit := backupKit{
		key: filepath.Join(root, "backup-key"), out: filepath.Join(root, "out"),
		work: filepath.Join(root, "work"), target: filepath.Join(root, "restored"),
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return backupKit{}, err
	}
	if err := os.WriteFile(kit.key, []byte(randomHex(backupKeyHexBytes)+"\n"), 0o600); err != nil {
		return backupKit{}, err
	}
	return kit, nil
}

func (s *stack) serverCommand(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), backupCommandWait)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, filepath.Join(s.bin, "dhow-server"), args...)
	cmd.Env = append(s.serverEnv(), "HOME="+os.Getenv("HOME"), "XDG_RUNTIME_DIR="+os.Getenv("XDG_RUNTIME_DIR"))
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("dhow-server %s: %w", args[0], err)
	}
	return out.String(), nil
}

func (s *stack) backupCreate(kit backupKit) (string, error) {
	out, err := s.serverCommand("backup", "create", "--out", kit.out, "--config", s.keyring,
		"--key-file", kit.key, "--pg-dump", pgToolPrefix+"pg_dump")
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, out)
	}
	files, err := filepath.Glob(filepath.Join(kit.out, backupFilePattern))
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("no backup file in %s: %s", kit.out, out)
	}
	return files[len(files)-1], nil
}

func (s *stack) backupRestore(kit backupKit, file string) (string, error) {
	return s.serverCommand("backup", "restore", file, "--key-file", kit.key, "--work-dir", kit.work,
		"--config-target", kit.target, "--pg-restore", pgToolPrefix+"pg_restore")
}

func tokenOf(t *testing.T, job string) int64 {
	t.Helper()
	ticks := shared.sink.of(job)
	require.NotEmpty(t, ticks, "job %s made no sink call", job)
	token, err := strconv.ParseInt(strings.TrimSpace(ticks[len(ticks)-1].Token), 10, 64)
	require.NoError(t, err)
	return token
}

func fencingSequence(t *testing.T) int64 {
	t.Helper()
	var last int64
	require.NoError(t, scanRow(shared.stack.dbURL, lastTokenSQL, &last))
	return last
}
