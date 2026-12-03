package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/backup"
)

const confirmPrefix = "replace-"

type restorePlan struct {
	items        []restoreItem
	overwrites   []string
	destinations []string
	inPlaceRoots []string
}

func backupRestoreCommand(ctx context.Context, host backupHost, opts backupOptions) (retErr error) {
	dbCfg, err := config.LoadMigrate(host.Getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	key, err := loadBackupKey(host, opts.KeyFile)
	if err != nil {
		return err
	}
	defer clear(key)
	tool, err := pgToolArgv(opts.PgTool, pgRestoreCmd)
	if err != nil {
		return err
	}
	target, err := newPgTarget(dbCfg.DatabaseURL)
	if err != nil {
		return err
	}
	stage, cleanup, err := stageForRestore(host, opts)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	content, err := readBackupFile(opts.File, key, stage)
	if err != nil {
		return err
	}
	if err := requireStaged(stage, backup.PartDatabase, backup.PartConfig); err != nil {
		return err
	}
	ring, err := checkBackupKeyring(ctx, content)
	if err != nil {
		return err
	}
	defer ring.Destroy()
	plan, err := planStagedConfig(host, stage, content.manifest, opts)
	if err != nil {
		return err
	}
	pool, err := config.OpenDatabase(ctx, dbCfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	tables, name, err := countUserTables(ctx, pool)
	if err != nil {
		return err
	}
	if err := checkRestoreAllowed(opts, tables, name, plan); err != nil {
		return err
	}
	l := &lines{w: host.Out}
	printRestorePlan(l, name, tables, plan)
	if err := runRestore(ctx, pool, stage, tool, target, tables > 0); err != nil {
		return err
	}
	floor, err := advanceFencingTokens(ctx, pool, host.Now())
	if err != nil {
		return err
	}
	if err := verifyKeyring(ctx, pool, ring); err != nil {
		return err
	}
	written, err := applyAfterRestore(stage, plan)
	if err != nil {
		return err
	}
	l.printf("Restored the database %s from %s (schema %d, version %s)", name, opts.File, content.manifest.SchemaVersion, content.manifest.DhowVersion)
	for _, w := range written {
		l.printf("Restored file: %s", w)
	}
	l.printf("Fencing counter moved to %d: every runner grant after the restore is above every token issued before it", floor)
	l.printf("Start dhow-server now; it applies the migrations it still needs.")
	return l.err
}

func runRestore(ctx context.Context, pool *pgxpool.Pool, stage string, tool []string, target pgTarget, wipe bool) error {
	if err := listDump(ctx, stage, tool, target); err != nil {
		return fmt.Errorf("the database dump in the backup cannot be read by the restore tool, so nothing was changed: %w", err)
	}
	if wipe {
		if err := wipeDatabase(ctx, pool); err != nil {
			return err
		}
	}
	err := restoreDatabase(ctx, stage, tool, target)
	if err != nil && wipe {
		return fmt.Errorf("%w: the database was cleared and the restore into it failed, so the database is EMPTY now. "+
			"The backup file and the backup key are intact: fix the cause below and run the same restore command again. "+
			"The restore tool said: %w", errRestoreWiped, err)
	}
	return err
}

func requireStaged(stage string, parts ...string) error {
	for _, name := range parts {
		info, err := os.Stat(filepath.Join(stage, name)) //nolint:gosec // A fixed name inside the staging directory of this run.
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%w: the part %s was not staged", backup.ErrManifest, name)
		}
	}
	return nil
}

func printRestorePlan(l *lines, database string, tables int64, plan restorePlan) {
	if tables > 0 {
		l.printf("The database %s holds %d tables; every schema in it is dropped before the restore", database, tables)
	}
	for _, d := range plan.destinations {
		l.printf("Config files go to: %s", d)
	}
	for _, o := range plan.overwrites {
		l.printf("Replaces: %s", o)
	}
}

func stageForRestore(host backupHost, opts backupOptions) (string, func() error, error) {
	info, err := os.Stat(opts.File)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil, errors.Join(errBackupFile, err)
	}
	work := opts.WorkDir
	if work == "" {
		work = config.DefaultBackupDir
	}
	if work, err = filepath.Abs(work); err != nil {
		return "", nil, fmt.Errorf("resolve the work directory: %w", err)
	}
	if err := checkWorkDir(work, true); err != nil {
		return "", nil, err
	}
	if err := sweepStaging(host, work); err != nil {
		return "", nil, err
	}
	if err := requireSpace(host, work, uint64(info.Size())+config.BackupSpaceMargin); err != nil { //nolint:gosec // A file size is never negative.
		return "", nil, err
	}
	if err := os.MkdirAll(work, backupDirPerm); err != nil {
		return "", nil, fmt.Errorf("create the work directory: %w", err)
	}
	if err := checkWorkDir(work, false); err != nil {
		return "", nil, err
	}
	stage, err := os.MkdirTemp(work, stagingPrefix)
	if err != nil {
		return "", nil, fmt.Errorf("create the staging directory: %w", err)
	}
	return stage, func() error { return os.RemoveAll(stage) }, nil
}

func planStagedConfig(host backupHost, stage string, m backup.Manifest, opts backupOptions) (restorePlan, error) {
	var allowed []string
	if opts.InPlace {
		var err error
		if allowed, err = allowedInPlaceRoots(host, opts); err != nil {
			return restorePlan{}, err
		}
	}
	destinations, err := validateDestinations(m.ConfigRoots, opts, allowed)
	if err != nil {
		return restorePlan{}, err
	}
	f, err := os.Open(filepath.Join(stage, backup.PartConfig)) //nolint:gosec // A fixed name inside the staging directory of this run.
	if err != nil {
		return restorePlan{}, fmt.Errorf("open the staged config archive: %w", err)
	}
	defer func() { _ = f.Close() }()
	items, overwrites, err := planConfigRestore(f, m.ConfigRoots, opts.ConfigTarget)
	if err != nil {
		return restorePlan{}, err
	}
	return restorePlan{items: items, overwrites: overwrites, destinations: destinations, inPlaceRoots: allowed}, nil
}

func applyAfterRestore(stage string, plan restorePlan) ([]string, error) {
	err := recheckInPlace(plan)
	var written []string
	if err == nil {
		written, err = applyStagedConfig(stage, plan.items)
	}
	if err != nil {
		return written, fmt.Errorf("%w: the database WAS restored, but the config files were not all written: %w. "+
			"Destinations: %s. Files written before it stopped: %s. Fix the cause and write the config again with the same restore "+
			"command, adding --force and the confirmation", errConfigAfterRestore, err, strings.Join(plan.destinations, ", "), strings.Join(written, ", "))
	}
	return written, nil
}

func recheckInPlace(plan restorePlan) error {
	if plan.inPlaceRoots == nil {
		return nil
	}
	for _, d := range plan.destinations {
		if err := checkInPlace(d, plan.inPlaceRoots); err != nil {
			return err
		}
	}
	return nil
}

func applyStagedConfig(stage string, items []restoreItem) (written []string, retErr error) {
	f, err := os.Open(filepath.Join(stage, backup.PartConfig)) //nolint:gosec // A fixed name inside the staging directory of this run.
	if err != nil {
		return nil, fmt.Errorf("open the staged config archive: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, f.Close()) }()
	return applyConfigRestore(f, items)
}

func checkRestoreAllowed(opts backupOptions, tables int64, database string, plan restorePlan) error {
	want := confirmPrefix + database
	flags := "--force --confirm " + want
	if tables > 0 && !opts.Force {
		return fmt.Errorf("%w: the database %q has %d tables; to replace what the backup holds, add %s", errRestoreRefused, database, tables, flags)
	}
	if len(plan.overwrites) > 0 && !opts.Force {
		return fmt.Errorf("%w: %s; add %s", errConfigExists, strings.Join(plan.overwrites, ", "), flags)
	}
	if (tables > 0 || opts.InPlace || len(plan.overwrites) > 0) && opts.Confirm != want {
		return fmt.Errorf("%w: this restore writes over data or to fixed paths; add --confirm %s", errRestoreRefused, want)
	}
	return nil
}

func listDump(ctx context.Context, stage string, tool []string, target pgTarget) (retErr error) {
	f, err := os.Open(filepath.Join(stage, backup.PartDatabase)) //nolint:gosec // A fixed name inside the staging directory of this run.
	if err != nil {
		return fmt.Errorf("open the staged database dump: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, f.Close()) }()
	return target.list(ctx, tool, f)
}

func restoreDatabase(ctx context.Context, stage string, tool []string, target pgTarget) (retErr error) {
	f, err := os.Open(filepath.Join(stage, backup.PartDatabase)) //nolint:gosec // A fixed name inside the staging directory of this run.
	if err != nil {
		return fmt.Errorf("open the staged database dump: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, f.Close()) }()
	return target.restore(ctx, tool, f)
}
