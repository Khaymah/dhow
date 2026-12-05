package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/backup"
	"github.com/Khaymah/dhow/internal/buildinfo"
)

const (
	timestampLayout = "20060102T150405Z"
	stagingPrefix   = ".staging-"
	partialSuffix   = ".partial"
	namePrefix      = "dhow-backup-"
)

var (
	errKeyRequired    = errors.New("the backup key is required: pass --key-file FILE or give the service the systemd credential " + config.CredentialBackupKey)
	errKeyringOutside = errors.New("the keyring file is not inside any config path of the backup; add its directory with --config")
	reUnsafeVersion   = regexp.MustCompile(`[^A-Za-z0-9._-]`)
)

func loadBackupKey(host backupHost, flagFile string) ([]byte, error) {
	file := flagFile
	if file == "" {
		file = config.BackupKeyCredential(host.Getenv)
	}
	if file == "" {
		return nil, errKeyRequired
	}
	return backup.ReadKeyFile(file)
}

func backupFileName(version string, at string) string {
	safe := reUnsafeVersion.ReplaceAllString(version, "_")
	if safe == "" {
		safe = "unknown"
	}
	return namePrefix + safe + "-" + at + backupExtension
}

func outputDir(opts backupOptions) (string, error) {
	dir := opts.Out
	if dir == "" {
		dir = config.DefaultBackupDir
	}
	if strings.ContainsRune(dir, 0) {
		return "", errors.New("the output directory is not valid")
	}
	return filepath.Abs(dir)
}

func backupCreateCommand(ctx context.Context, host backupHost, opts backupOptions) (retErr error) {
	dbCfg, err := config.LoadMigrate(host.Getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	ringCfg, err := config.LoadKeyring(host.Getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	limits, err := config.LoadBackupLimits(host.Getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	key, err := loadBackupKey(host, opts.KeyFile)
	if err != nil {
		return err
	}
	defer clear(key)
	tool, err := pgToolArgv(opts.PgTool, pgDumpDefault)
	if err != nil {
		return err
	}
	target, err := newPgTarget(dbCfg.DatabaseURL)
	if err != nil {
		return err
	}
	roots, err := resolveConfigRoots(opts.Config)
	if err != nil {
		return err
	}
	entries, configBytes, err := scanConfig(roots)
	if err != nil {
		return err
	}
	keyringEntry, ok := entryNameFor(roots, ringCfg.Path)
	if !ok {
		return errKeyringOutside
	}
	out, err := outputDir(opts)
	if err != nil {
		return err
	}
	if err := checkWorkDir(out, true); err != nil {
		return err
	}
	pool, err := config.OpenDatabase(ctx, dbCfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	info, err := readDatabaseInfo(ctx, pool, dbCfg.Dev)
	if err != nil {
		return err
	}
	provider, err := app.OpenKeyring(ringCfg)
	if err != nil {
		return err
	}
	if err := verifyKeyring(ctx, pool, provider.Keyring()); err != nil {
		return err
	}
	if err := requireWithinLimit(limits.MaxBytes, uint64(max(info.sizeBytes, 0)+max(configBytes, 0))); err != nil {
		return err
	}
	if err := sweepStaging(host, out); err != nil {
		return err
	}
	if err := requireSpace(host, out, createNeed(info.sizeBytes, configBytes)); err != nil {
		return err
	}
	m := backup.Manifest{
		DhowVersion: buildinfo.Get().Version, SchemaVersion: info.schemaVersion, SchemaFloor: info.floor,
		CreatedAt: host.Now().UTC().Truncate(time.Second), Excluded: []string{"DHOW_BLOB_DIR"}, Keyring: info.keks,
		KeyringEntry: keyringEntry, ConfigRoots: roots,
	}
	final, err := writeBackup(ctx, host, backupJob{out: out, key: key, manifest: m, tool: tool, target: target, entries: entries})
	if err != nil {
		return err
	}
	if err := requireFileWithinLimit(final, limits.MaxBytes); err != nil {
		return err
	}
	if limits.Keep == 0 {
		return nil
	}
	return pruneBackups(ctx, host, out, limits.Keep, filepath.Base(final), verifyWithKey(ctx, key))
}

type backupJob struct {
	out      string
	key      []byte
	manifest backup.Manifest
	tool     []string
	target   pgTarget
	entries  []configEntry
}

func writeBackup(ctx context.Context, host backupHost, job backupJob) (final string, retErr error) {
	if err := os.MkdirAll(job.out, backupDirPerm); err != nil {
		return "", fmt.Errorf("create the output directory: %w", err)
	}
	if err := checkWorkDir(job.out, false); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(job.out, stagingPrefix)
	if err != nil {
		return "", fmt.Errorf("create the staging directory: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, os.RemoveAll(stage)) }()
	parts, err := stageParts(ctx, stage, job)
	if err != nil {
		return "", err
	}
	job.manifest.Parts = parts
	final = filepath.Join(job.out, backupFileName(job.manifest.DhowVersion, job.manifest.CreatedAt.Format(timestampLayout)))
	size, err := writeBackupFile(final, stage, job)
	if err != nil {
		return "", err
	}
	l := &lines{w: host.Out}
	l.printf("Backup written: %s", final)
	l.printf("Size: %d bytes; schema %d; floor %s; %d parts", size, job.manifest.SchemaVersion, job.manifest.SchemaFloor, len(parts))
	l.printf("Not included: DHOW_BLOB_DIR (artifacts and caches are built again)")
	return final, l.err
}

func stageParts(ctx context.Context, stage string, job backupJob) ([]backup.Part, error) {
	dumpPath := filepath.Join(stage, backup.PartDatabase)
	if err := withNewFile(dumpPath, func(f *os.File) error { return job.target.dump(ctx, job.tool, f) }); err != nil {
		return nil, err
	}
	configPath := filepath.Join(stage, backup.PartConfig)
	if err := withNewFile(configPath, func(f *os.File) error { return writeConfigTar(f, job.entries) }); err != nil {
		return nil, err
	}
	var parts []backup.Part
	for _, p := range []struct{ name, kind, path string }{
		{backup.PartDatabase, backup.KindDatabase, dumpPath}, {backup.PartConfig, backup.KindConfig, configPath},
	} {
		part, err := backup.DescribeFile(func() (io.ReadCloser, error) { return os.Open(p.path) }, p.name, p.kind)
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func withNewFile(path string, fill func(f *os.File) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, backupFilePerm) //nolint:gosec // O_EXCL, under a directory made for this run.
	if err != nil {
		return fmt.Errorf("create %s: %w", filepath.Base(path), err)
	}
	return errors.Join(fill(f), f.Sync(), f.Close())
}

func writeBackupFile(final, stage string, job backupJob) (size int64, retErr error) {
	partial := final + partialSuffix
	f, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, backupFilePerm) //nolint:gosec // O_EXCL, in the directory the operator chose.
	if err != nil {
		return 0, fmt.Errorf("create the backup file: %w", err)
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, os.Remove(partial))
		}
	}()
	open := func(p backup.Part) (io.ReadCloser, error) { return os.Open(filepath.Join(stage, p.Name)) } //nolint:gosec // The part names are fixed by this command.
	if err := backup.Write(f, job.key, job.manifest, open); err != nil {
		return 0, errors.Join(err, f.Close())
	}
	info, statErr := f.Stat()
	if err := errors.Join(statErr, f.Sync(), f.Close()); err != nil {
		return 0, fmt.Errorf("finish the backup file: %w", err)
	}
	if err := os.Rename(partial, final); err != nil {
		return 0, fmt.Errorf("move the backup file into place: %w", err)
	}
	return info.Size(), syncDirectory(filepath.Dir(final))
}

func syncDirectory(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // The directory is the one this command wrote into.
	if err != nil {
		return fmt.Errorf("open %s: %w", dir, err)
	}
	return errors.Join(d.Sync(), d.Close())
}
