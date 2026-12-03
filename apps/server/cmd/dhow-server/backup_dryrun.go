package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
	"github.com/Khaymah/dhow/internal/backup"
	"github.com/Khaymah/dhow/internal/buildinfo"
)

const (
	flagAgainstBackup  = "against-backup"
	tempDatabasePrefix = "dhow_dryrun_"
	tempNameRandom     = 8
	dryRunApplyTimeout = 10 * time.Minute
	tempDropTimeout    = 30 * time.Second
	sqlStateNoRight    = "42501"
	exitDryRunCreate   = 98
	exitDryRunRestore  = 99
	exitDryRunMigrate  = 100
	dryRunUsage        = "usage: dhow-server migrate dry-run --against-backup FILE [--key-file FILE] [--work-dir DIR] [--pg-restore CMD] [--admin-url-file FILE] [--timeout 10m]"
)

var (
	reTempDatabase       = regexp.MustCompile(`^` + tempDatabasePrefix + `[0-9a-f]{16}$`)
	errDryRunUsage       = errors.New(dryRunUsage)
	errDryRunCreate      = errors.New("MIGRATE_DRYRUN_NO_DATABASE: the temporary database could not be created; the live database was not touched")
	errDryRunRestore     = errors.New("MIGRATE_DRYRUN_RESTORE_FAILED: the backup could not be restored into the temporary database; the live database was not touched")
	errDryRunMigrate     = errors.New("MIGRATE_DRYRUN_MIGRATION_FAILED: a pending migration failed on the restored copy of the backup; the live database was not touched")
	errDryRunSameName    = errors.New("the temporary database name is the name of the live database")
	errDryRunAdminURL    = errors.New("the database address is not usable for a dry run")
	errDryRunURLQuery    = fmt.Errorf("%w: its query must not set dbname, host, hostaddr, port, service, servicefile, user or passfile, because they can send the restore to another database", errDryRunAdminURL)
	errDryRunWrongDB     = errors.New("the connection did not reach the temporary database, so nothing was restored or applied")
	errDryRunAdminRights = errors.New("the admin database user may not create a database owned by the Dhow database user; pass --admin-url-file with the address of a user that has CREATEDB and is a member of the Dhow database user (a superuser works but is not needed); the restore and the migrations never run as that user")
	errDryRunLiveURL     = errors.New("the database address has no user name")
)

type dryRunOptions struct {
	File         string
	KeyFile      string
	WorkDir      string
	PgTool       string
	AdminURLFile string
	Timeout      time.Duration
	migrator     migratorFactory
}

type migratorFactory func(*pgxpool.Pool, migrations.Binary) (*migrations.Migrator, error)

func parseAgainstBackup(args []string) (dryRunOptions, bool, error) {
	if len(args) == 0 || args[0] != app.MigrateDryRun {
		return dryRunOptions{}, false, nil
	}
	flags := flag.NewFlagSet(app.MigrateDryRun, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var opts dryRunOptions
	flags.StringVar(&opts.File, flagAgainstBackup, "", "")
	flags.StringVar(&opts.KeyFile, "key-file", "", "")
	flags.StringVar(&opts.WorkDir, "work-dir", "", "")
	flags.StringVar(&opts.PgTool, "pg-restore", "", "")
	flags.StringVar(&opts.AdminURLFile, "admin-url-file", "", "")
	flags.DurationVar(&opts.Timeout, "timeout", dryRunApplyTimeout, "")
	seen := false
	for _, a := range args[1:] {
		seen = seen || a == "--"+flagAgainstBackup || strings.HasPrefix(a, "--"+flagAgainstBackup+"=") || a == "-"+flagAgainstBackup || strings.HasPrefix(a, "-"+flagAgainstBackup+"=")
	}
	if !seen {
		return dryRunOptions{}, false, nil
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || opts.File == "" || opts.Timeout <= 0 {
		return dryRunOptions{}, true, errDryRunUsage
	}
	return opts, true, nil
}

func runMigrateAgainstBackup(ctx context.Context, opts dryRunOptions) error {
	return asBackupError(migrateAgainstBackup(ctx, osBackupHost(os.Stdout), opts))
}

type dryRunDatabase struct {
	name  string
	url   string
	admin *pgx.Conn
}

func tempDatabaseName() (string, error) {
	b := make([]byte, tempNameRandom)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return tempDatabasePrefix + hex.EncodeToString(b), nil
}

var forbiddenQueryKeys = []string{"dbname", "host", "hostaddr", "port", "service", "servicefile", "user", "passfile"}

func checkDryRunURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return errDatabaseDB
	}
	for name := range u.Query() {
		if slices.Contains(forbiddenQueryKeys, strings.ToLower(name)) {
			return errDryRunURLQuery
		}
	}
	return nil
}

func requireConnectedTo(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, name string,
) error {
	var got string
	if err := q.QueryRow(ctx, databaseNameSQL).Scan(&got); err != nil {
		return fmt.Errorf("read the name of the database: %w", err)
	}
	if got != name {
		return errDryRunWrongDB
	}
	return nil
}

func requireAddressReaches(ctx context.Context, address, name string) (retErr error) {
	conn, err := pgx.Connect(ctx, address)
	if err != nil {
		return fmt.Errorf("connect to the temporary database: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, conn.Close(ctx)) }()
	return requireConnectedTo(ctx, conn, name)
}

func withDatabaseName(raw, name string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errDatabaseDB
	}
	u.Path, u.RawPath = "/"+name, ""
	return u.String(), nil
}

func adminURL(live config.MigrateConfig, file string) (string, error) {
	if file == "" {
		return live.DatabaseURL, nil
	}
	raw, err := config.ReadSecretFile(file)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errDryRunAdminURL, err)
	}
	checked, err := config.LoadMigrate(func(name string) string {
		switch name {
		case config.EnvDatabaseURL:
			return raw
		case config.EnvDev:
			return strconv.FormatBool(live.Dev)
		}
		return ""
	})
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", errDryRunAdminURL, file, err)
	}
	return checked.DatabaseURL, nil
}

func liveRole(liveURL string) (string, error) {
	cfg, err := pgx.ParseConfig(liveURL)
	if err != nil || cfg.User == "" {
		return "", errDryRunLiveURL
	}
	return cfg.User, nil
}

func createTempDatabase(ctx context.Context, l *lines, now time.Time, admin, liveURL string) (*dryRunDatabase, error) {
	name, err := tempDatabaseName()
	if err != nil {
		return nil, err
	}
	target, err := withDatabaseName(liveURL, name)
	if err != nil {
		return nil, err
	}
	role, err := liveRole(liveURL)
	if err != nil {
		return nil, err
	}
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return nil, fmt.Errorf("%w: connect: %w", errDryRunCreate, err)
	}
	var current string
	if err := conn.QueryRow(ctx, databaseNameSQL).Scan(&current); err != nil {
		return nil, errors.Join(errDryRunCreate, err, conn.Close(ctx))
	}
	if current == name || !reTempDatabase.MatchString(name) {
		return nil, errors.Join(errDryRunSameName, conn.Close(ctx))
	}
	if err := sweepTempDatabases(ctx, conn, l, now); err != nil {
		return nil, errors.Join(err, conn.Close(ctx))
	}
	db := &dryRunDatabase{name: name, url: target, admin: conn}
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+quoted+" OWNER "+pgx.Identifier{role}.Sanitize()); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == sqlStateNoRight {
			err = errors.Join(errDryRunAdminRights, err)
		}
		return nil, errors.Join(errDryRunCreate, err, conn.Close(ctx))
	}
	if _, err := conn.Exec(ctx, "REVOKE CONNECT ON DATABASE "+quoted+" FROM PUBLIC"); err != nil {
		return nil, errors.Join(errDryRunCreate, err, db.drop(ctx))
	}
	if _, err := conn.Exec(ctx, "COMMENT ON DATABASE "+quoted+" IS '"+tempDatabaseStamp+now.UTC().Format(time.RFC3339)+"'"); err != nil {
		return nil, errors.Join(errDryRunCreate, err, db.drop(ctx))
	}
	return db, nil
}

func (d *dryRunDatabase) drop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tempDropTimeout)
	defer cancel()
	_, err := d.admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d.name}.Sanitize()+" WITH (FORCE)")
	if err != nil {
		err = fmt.Errorf("drop the temporary database %s yourself, it is safe to remove: %w", d.name, err)
	}
	return errors.Join(err, d.admin.Close(ctx))
}

func migrateAgainstBackup(ctx context.Context, host backupHost, opts dryRunOptions) (retErr error) {
	live, err := config.LoadMigrate(host.Getenv)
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
	admin, err := adminURL(live, opts.AdminURLFile)
	if err != nil {
		return err
	}
	for _, address := range []string{live.DatabaseURL, admin} {
		if err := checkDryRunURL(address); err != nil {
			return err
		}
	}
	stage, cleanup, err := stageForRestore(host, backupOptions{File: opts.File, WorkDir: opts.WorkDir})
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	content, err := readBackupFile(opts.File, key, stage, backup.PartDatabase)
	if err != nil {
		return err
	}
	if err := requireStaged(stage, backup.PartDatabase); err != nil {
		return err
	}
	ring, err := checkBackupKeyring(ctx, content)
	if err != nil {
		return err
	}
	ring.Destroy()
	l := &lines{w: host.Out}
	m := content.manifest
	l.printf("Backup: %s (dhow %s, schema %d, floor %s, taken %s)", opts.File, m.DhowVersion, m.SchemaVersion, m.SchemaFloor, m.CreatedAt.Format(timestampLayout))
	temp, err := createTempDatabase(ctx, l, host.Now(), admin, live.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, temp.drop(ctx)) }()
	l.printf("Restoring the database part into the temporary database %s", temp.name)
	if err := restoreIntoTemp(ctx, stage, tool, temp); err != nil {
		return errors.Join(errDryRunRestore, err)
	}
	newMigrator := opts.migrator
	if newMigrator == nil {
		newMigrator = migrations.NewMigrator
	}
	if err := applyOnCopy(ctx, l, temp, newMigrator, live.Dev, opts.Timeout); err != nil {
		return err
	}
	l.printf("The temporary database was dropped. The live database was not touched.")
	return l.err
}

func restoreIntoTemp(ctx context.Context, stage string, tool []string, temp *dryRunDatabase) error {
	target, err := newPgTarget(temp.url)
	if err != nil {
		return err
	}
	if err := requireAddressReaches(ctx, temp.url, temp.name); err != nil {
		return err
	}
	if err := listDump(ctx, stage, tool, target); err != nil {
		return fmt.Errorf("the restore tool cannot read the database dump in the backup: %w", err)
	}
	return restoreDatabase(ctx, stage, tool, target)
}

func applyOnCopy(ctx context.Context, l *lines, temp *dryRunDatabase, newMigrator migratorFactory, dev bool, timeout time.Duration) (retErr error) {
	pool, err := config.OpenDatabase(ctx, temp.url)
	if err != nil {
		return errors.Join(errDryRunRestore, err)
	}
	defer pool.Close()
	if err := requireConnectedTo(ctx, pool, temp.name); err != nil {
		return errors.Join(errDryRunRestore, err)
	}
	m, err := newMigrator(pool, migrations.Binary{Version: buildinfo.Get().Version, Dev: dev})
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, m.Close()) }()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	before, err := m.Status(ctx)
	if err != nil {
		return err
	}
	if before.State == migrations.SchemaIncompatible {
		return &migrations.IncompatibleError{Status: before}
	}
	entries, err := m.Plan(ctx)
	if err != nil {
		return err
	}
	pending := migrations.Pending(entries)
	l.printf("The restored copy is at migration %d and this binary knows up to %d: %d pending", before.DBVersion, before.Latest, len(pending))
	for _, e := range pending {
		l.printf("  %05d %s (%s)", e.Version, e.Name, phaseLabelOf(e.Phase))
	}
	after, err := m.Apply(ctx)
	if err != nil {
		var incompatible *migrations.IncompatibleError
		if errors.As(err, &incompatible) {
			return err
		}
		return fmt.Errorf("%w: %w", errDryRunMigrate, err)
	}
	l.printf("Result: every pending migration applied to the copy; it is at migration %d, state %s", after.DBVersion, after.State)
	return l.err
}

func phaseLabelOf(phase string) string {
	if phase == "" {
		return "expand (before the rule)"
	}
	return phase
}
