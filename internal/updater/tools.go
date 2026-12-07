package updater

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Khaymah/dhow/internal/safefile"
)

const (
	backupWrittenPrefix = "Backup written: "
	restoreConfirmation = "replace-"
	keepEnvironment     = "DHOW_BACKUP_KEEP="
	databaseURLFileEnv  = "DHOW_DATABASE_URL_FILE="
	credentialsDirEnv   = "CREDENTIALS_DIRECTORY="
	homeEnv             = "HOME="
	databaseTimeout     = 15 * time.Second
	databaseQuery       = "SELECT current_setting('server_version_num')::int, pg_database_size(current_database())"
	versionNumberDivide = 10000
	maxSecretBytes      = 64 << 10
)

var (
	backupFilePattern = regexp.MustCompile(`^dhow-backup-[A-Za-z0-9._-]+-\d{8}T\d{6}Z\.dhowbak$`)
	dumpMajorPattern  = regexp.MustCompile(`\b(\d{1,3})(?:\.\d+)*\b`)
)

type CommandTools struct {
	Runner       Runner
	KeyFile      string
	DatabaseURL  string
	DatabaseName string
	BackupDir    string
	DumpCommand  string
	ServiceUser  string
	AdminURLFile string
	SecretDir    string
}

func (t CommandTools) Database(ctx context.Context) (DatabaseInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	conn, err := pgx.Connect(ctx, t.DatabaseURL)
	if err != nil {
		return DatabaseInfo{}, fmt.Errorf("connect to the database: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	var number int
	var size int64
	if err := conn.QueryRow(ctx, databaseQuery).Scan(&number, &size); err != nil {
		return DatabaseInfo{}, fmt.Errorf("read the database version and size: %w", err)
	}
	return DatabaseInfo{Major: number / versionNumberDivide, Bytes: size}, nil
}

func (t CommandTools) DumpMajor(ctx context.Context) (int, error) {
	out, err := t.Runner.Run(ctx, Command{Name: t.DumpCommand, Args: []string{"--version"}})
	if err != nil {
		return 0, err
	}
	m := dumpMajorPattern.FindSubmatch(out)
	if m == nil {
		return 0, errors.New("the version of pg_dump could not be read")
	}
	return strconv.Atoi(string(m[1]))
}

func (t CommandTools) BackupCreate(ctx context.Context, binary string, keep int) (string, error) {
	out, err := t.Runner.Run(ctx, Command{
		Name: binary,
		Args: []string{"backup", "create", "--out", t.BackupDir, "--key-file", t.KeyFile},
		Env:  []string{keepEnvironment + strconv.Itoa(keep)},
	})
	if err != nil {
		return "", err
	}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		path, ok := strings.CutPrefix(scanner.Text(), backupWrittenPrefix)
		if !ok {
			continue
		}
		if filepath.Dir(path) != filepath.Clean(t.BackupDir) || !backupFilePattern.MatchString(filepath.Base(path)) {
			return "", fmt.Errorf("the backup command named a file outside the backup directory: %q", path)
		}
		return path, nil
	}
	return "", errors.New("the backup command did not say where it wrote the backup")
}

const (
	firstInheritedFD = 3
	secretFileMode   = 0o400
	inheritedPath    = "/dev/fd/"
)

func (t CommandTools) secretFD(data []byte, cred *syscall.Credential) (*os.File, error) {
	f, err := os.CreateTemp(t.SecretDir, ".secret-*")
	if err != nil {
		return nil, fmt.Errorf("create a secret descriptor: %w", err)
	}
	if err := os.Remove(f.Name()); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	steps := []error{f.Chmod(secretFileMode)}
	if cred != nil {
		steps = append(steps, f.Chown(int(cred.Uid), int(cred.Gid)))
	}
	_, werr := f.Write(data)
	_, serr := f.Seek(0, io.SeekStart)
	if err := errors.Join(append(steps, werr, serr)...); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

func (t CommandTools) readSecret(path string) ([]byte, error) {
	data, err := safefile.ReadRegular(path, maxSecretBytes)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, nil
}

func (t CommandTools) DryRun(ctx context.Context, binary, backup, workDir string) (err error) {
	cred, err := credentialFor(t.ServiceUser)
	if err != nil {
		return err
	}
	key, err := t.readSecret(t.KeyFile)
	if err != nil {
		return err
	}
	secrets := [][]byte{key, append([]byte(t.DatabaseURL), '\n')}
	if t.AdminURLFile != "" {
		admin, err := t.readSecret(t.AdminURLFile)
		if err != nil {
			return err
		}
		secrets = append(secrets, admin)
	}
	var inherit []*os.File
	defer func() {
		for _, f := range inherit {
			err = errors.Join(err, f.Close())
		}
	}()
	for _, data := range secrets {
		f, err := t.secretFD(data, cred)
		if err != nil {
			return err
		}
		inherit = append(inherit, f)
	}
	path := func(i int) string { return inheritedPath + strconv.Itoa(firstInheritedFD+i) }
	args := []string{"migrate", "dry-run", "--against-backup", backup, "--key-file", path(0), "--work-dir", workDir}
	if t.AdminURLFile != "" {
		args = append(args, "--admin-url-file", path(2))
	}
	_, err = t.Runner.Run(ctx, Command{
		Name: binary, Args: args, Inherit: inherit, User: t.ServiceUser, Dir: workDir,
		Env: []string{databaseURLFileEnv + path(1), credentialsDirEnv, homeEnv + workDir},
	})
	return err
}

func (t CommandTools) BackupRestore(ctx context.Context, binary, backup string) error {
	_, err := t.Runner.Run(ctx, Command{
		Name: binary,
		Args: []string{"backup", "restore", backup, "--in-place", "--force", "--confirm", restoreConfirmation + t.DatabaseName, "--key-file", t.KeyFile},
	})
	return err
}
