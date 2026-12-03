package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	"github.com/Khaymah/dhow/internal/backup"
)

const (
	commandBackup   = "backup"
	backupCreate    = "create"
	backupList      = "list"
	backupVerify    = "verify"
	backupRestore   = "restore"
	backupFilePerm  = 0o600
	backupDirPerm   = 0o700
	backupExtension = ".dhowbak"
	backupUsage     = "usage: dhow-server backup create [--out DIR] [--config PATH]... | list [--out DIR] | verify FILE | restore FILE " +
		"(--config-target DIR | --in-place [--in-place-root DIR]...) [--work-dir DIR] [--force] [--confirm replace-DATABASE]; create, verify and restore take --key-file FILE " +
		"(the default is the systemd credential " + config.CredentialBackupKey + "), and create and restore take --pg-dump or --pg-restore " +
		"with the command to run (the default is pg_dump or pg_restore)"
)

var errBackupUsage = errors.New(backupUsage)

type backupOptions struct {
	Command      string
	File         string
	Out          string
	KeyFile      string
	Config       []string
	ConfigTarget string
	WorkDir      string
	PgTool       string
	Force        bool
	InPlace      bool
	InPlaceRoots []string
	Confirm      string
}

func parseBackupArgs(args []string) (backupOptions, error) {
	if len(args) == 0 {
		return backupOptions{}, errBackupUsage
	}
	opts := backupOptions{Command: args[0]}
	flags := flag.NewFlagSet(commandBackup+" "+opts.Command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	needsFile := false
	switch opts.Command {
	case backupCreate:
		flags.StringVar(&opts.Out, "out", "", "")
		flags.Func("config", "", func(v string) error {
			opts.Config = append(opts.Config, v)
			return nil
		})
		flags.StringVar(&opts.PgTool, "pg-dump", "", "")
		flags.StringVar(&opts.KeyFile, "key-file", "", "")
	case backupList:
		flags.StringVar(&opts.Out, "out", "", "")
	case backupVerify:
		needsFile = true
		flags.StringVar(&opts.KeyFile, "key-file", "", "")
	case backupRestore:
		needsFile = true
		flags.StringVar(&opts.KeyFile, "key-file", "", "")
		flags.StringVar(&opts.ConfigTarget, "config-target", "", "")
		flags.StringVar(&opts.WorkDir, "work-dir", "", "")
		flags.StringVar(&opts.PgTool, "pg-restore", "", "")
		flags.BoolVar(&opts.Force, "force", false, "")
		flags.BoolVar(&opts.InPlace, "in-place", false, "")
		flags.Func("in-place-root", "", func(v string) error {
			opts.InPlaceRoots = append(opts.InPlaceRoots, v)
			return nil
		})
		flags.StringVar(&opts.Confirm, "confirm", "", "")
	default:
		return backupOptions{}, errBackupUsage
	}
	rest := args[1:]
	if needsFile && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		opts.File, rest = rest[0], rest[1:]
	}
	if err := flags.Parse(rest); err != nil {
		return backupOptions{}, errBackupUsage
	}
	tail := flags.Args()
	if needsFile && opts.File == "" && len(tail) > 0 {
		opts.File = tail[0]
		if err := flags.Parse(tail[1:]); err != nil {
			return backupOptions{}, errBackupUsage
		}
		tail = flags.Args()
	}
	if len(tail) != 0 || (needsFile && opts.File == "") {
		return backupOptions{}, errBackupUsage
	}
	return opts, nil
}

type backupHost struct {
	Out       io.Writer
	Getenv    func(string) string
	Now       func() time.Time
	FreeBytes func(path string) (uint64, error)
	ConfigDir string
}

func osBackupHost(out io.Writer) backupHost {
	return backupHost{Out: out, Getenv: os.Getenv, Now: time.Now, FreeBytes: freeBytes, ConfigDir: config.DefaultBackupConfigDir}
}

func runBackup(ctx context.Context, args []string) error {
	return runBackupWith(ctx, args, osBackupHost(os.Stdout))
}

func runBackupWith(ctx context.Context, args []string, host backupHost) error {
	opts, err := parseBackupArgs(args)
	if err != nil {
		return err
	}
	switch opts.Command {
	case backupCreate:
		err = backupCreateCommand(ctx, host, opts)
	case backupList:
		err = backupListCommand(host, opts)
	case backupVerify:
		err = backupVerifyCommand(ctx, host, opts)
	default:
		err = backupRestoreCommand(ctx, host, opts)
	}
	return asBackupError(err)
}

type backupError struct {
	code int
	name string
	err  error
}

func (e *backupError) Error() string { return e.err.Error() }

func (e *backupError) Unwrap() error { return e.err }

func (e *backupError) ExitCode() int { return e.code }

func (e *backupError) Name() string { return e.name }

var (
	errNoSpace            = errors.New("BACKUP_NO_SPACE: there is not enough free space; nothing was written")
	errRestoreRefused     = errors.New("BACKUP_RESTORE_REFUSED: the restore was refused; nothing was changed")
	errRestoreWiped       = errors.New("BACKUP_RESTORE_FAILED_AFTER_WIPE")
	errConfigAfterRestore = errors.New("BACKUP_CONFIG_WRITE_FAILED")
	errFencingAdvance     = errors.New("BACKUP_FENCING_ADVANCE_FAILED")
)

const (
	exitNoSpace        = 91
	exitRestoreRefused = 92
	exitRestoreWiped   = 93
	exitNoKeyring      = 94
	exitConfigWrite    = 95
	exitTooLarge       = 96
	exitPrune          = 97
	exitFencingAdvance = 101
)

var backupExitCodes = map[string]int{
	backup.CodeNotBackup:         80,
	backup.CodeUnsupportedFormat: 81,
	backup.CodeWrongKey:          82,
	backup.CodeCorrupt:           83,
	backup.CodeTruncated:         84,
	backup.CodeChunkMissing:      85,
	backup.CodeChunkOrder:        86,
	backup.CodeTrailingData:      87,
	backup.CodeManifest:          88,
	backup.CodePartMismatch:      89,
	backup.CodeKeyFile:           90,
}

type exitRule struct {
	match []error
	code  int
	name  string
}

var exitRules = []exitRule{
	{[]error{errNoSpace}, exitNoSpace, apperrors.CodeBackupNoSpace},
	{[]error{errRestoreWiped}, exitRestoreWiped, apperrors.CodeBackupRestoreWiped},
	{[]error{errConfigAfterRestore}, exitConfigWrite, apperrors.CodeBackupConfigWriteFailed},
	{[]error{errFencingAdvance}, exitFencingAdvance, apperrors.CodeBackupFencingAdvanceFailed},
	{[]error{errRestoreRefused, errConfigExists, errConfigWhere, errConfigDestination, errConfigConflict}, exitRestoreRefused, apperrors.CodeBackupRestoreRefused},
	{[]error{errBackupHasNoKR}, exitNoKeyring, apperrors.CodeBackupNoKeyring},
	{[]error{errDryRunCreate, errDryRunSameName, errDryRunAdminURL}, exitDryRunCreate, apperrors.CodeDryRunNoDatabase},
	{[]error{errDryRunRestore}, exitDryRunRestore, apperrors.CodeDryRunRestoreFailed},
	{[]error{errDryRunMigrate}, exitDryRunMigrate, apperrors.CodeDryRunMigrationFailed},
	{[]error{errTooLarge}, exitTooLarge, apperrors.CodeBackupTooLarge},
	{[]error{errPruneFailed}, exitPrune, apperrors.CodeBackupPruneFailed},
}

func asBackupError(err error) error {
	if err == nil {
		return nil
	}
	for _, rule := range exitRules {
		for _, m := range rule.match {
			if errors.Is(err, m) {
				return &backupError{code: rule.code, name: rule.name, err: err}
			}
		}
	}
	if name := backup.CodeOf(err); name != "" {
		if code, ok := backupExitCodes[name]; ok {
			return &backupError{code: code, name: name, err: fmt.Errorf("%s: %w", name, err)}
		}
	}
	return err
}

type lines struct {
	w   io.Writer
	err error
}

func (l *lines) printf(format string, args ...any) {
	if l.err != nil {
		return
	}
	if _, err := fmt.Fprintf(l.w, format+"\n", args...); err != nil {
		l.err = fmt.Errorf("write the output: %w", err)
	}
}
