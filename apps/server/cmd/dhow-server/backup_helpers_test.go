package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
	"github.com/Khaymah/dhow/internal/backup"
)

const (
	minPgMajor = 18
	markerText = "backup-marker-plaintext-7f3a"
	sealedText = "sealed-before-backup-9c1e"
	sealLabel  = "dhow/backup-test"
	noiseRows  = 120_000
)

var rePgMajor = regexp.MustCompile(`\(PostgreSQL\) (\d+)`)

type backupEnv struct {
	t           *testing.T
	admin       *pgxpool.Pool
	srcURL      string
	dstURL      string
	srcName     string
	dstName     string
	password    string
	cfgDir      string
	keyringPath string
	secretKey   string
	keyFile     string
	keyBytes    []byte
	outDir      string
	workDir     string
	hostConfig  string
	pgDump      string
	pgRestore   string
	sealed      []byte
	dbURL       string
	out         *bytes.Buffer
	freeBytes   func(string) (uint64, error)
	extraEnv    map[string]string
	migrator    migratorFactory
	now         time.Time
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return hex.EncodeToString(b)
}

func pgTools(t *testing.T) (string, string) {
	t.Helper()
	argv := strings.Fields(config.TestPgDump())
	out, err := exec.CommandContext(t.Context(), argv[0], append(slices.Clone(argv[1:]), "--version")...).Output()
	major := 0
	if m := rePgMajor.FindSubmatch(out); err == nil && m != nil {
		major, _ = strconv.Atoi(string(m[1]))
	}
	if major < minPgMajor {
		msg := "a pg_dump for PostgreSQL 18 is needed; set " + config.EnvTestPgDump + ", e.g. \"docker run --rm --network host postgres:18 pg_dump\""
		if config.RunningInCI() {
			t.Fatal(msg)
		}
		t.Skip(msg)
	}
	dump := slices.Clone(argv)
	if base := filepath.Base(dump[0]); (base == "docker" || base == "podman") && len(dump) > 2 && dump[1] == "run" {
		dump = slices.Concat(dump[:2], []string{"-i", "-e", "PGPASSWORD"}, dump[2:])
	}
	restore := slices.Clone(dump)
	restore[len(restore)-1] = pgRestoreCmd
	return strings.Join(dump, " "), strings.Join(restore, " ")
}

func databaseURL(t *testing.T, base, name string) string {
	t.Helper()
	u, err := url.Parse(base)
	require.NoError(t, err)
	u.Path = "/" + name
	return u.String()
}

func newBackupEnv(t *testing.T) *backupEnv {
	t.Helper()
	base := config.TestDatabaseURL()
	if base == "" {
		if config.RunningInCI() {
			t.Fatal(config.EnvTestDatabaseURL + " must be set in CI")
		}
		t.Skip(config.EnvTestDatabaseURL + " not set")
	}
	dump, restore := pgTools(t)
	admin, err := pgxpool.New(t.Context(), base)
	require.NoError(t, err)
	t.Cleanup(admin.Close)
	e := &backupEnv{t: t, admin: admin, pgDump: dump, pgRestore: restore, out: &bytes.Buffer{}, freeBytes: freeBytes}
	e.srcName, e.dstName = "bk_src_"+randomHex(t, 4), "bk_dst_"+randomHex(t, 4)
	for _, name := range []string{e.srcName, e.dstName} {
		_, err := admin.Exec(t.Context(), "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
		require.NoError(t, err)
		t.Cleanup(func() {
			_, dropErr := admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
			require.NoError(t, dropErr)
		})
	}
	e.now = time.Date(2026, 12, 3, 9, 30, 15, 0, time.UTC)
	e.srcURL, e.dstURL = databaseURL(t, base, e.srcName), databaseURL(t, base, e.dstName)
	e.dbURL = e.srcURL
	parsed, err := url.Parse(base)
	require.NoError(t, err)
	e.password, _ = parsed.User.Password()
	e.seedSource()
	return e
}

func (e *backupEnv) pool(dbURL string) *pgxpool.Pool {
	e.t.Helper()
	pool, err := pgxpool.New(e.t.Context(), dbURL)
	require.NoError(e.t, err)
	e.t.Cleanup(pool.Close)
	return pool
}

func (e *backupEnv) seedSource() {
	t := e.t
	ctx := t.Context()
	pool := e.pool(e.srcURL)
	m, err := migrations.NewMigrator(pool, migrations.Binary{})
	require.NoError(t, err)
	_, err = m.Up(ctx)
	require.NoError(t, err)
	require.NoError(t, m.Close())
	root := t.TempDir()
	e.cfgDir = filepath.Join(root, "etc", "dhow")
	require.NoError(t, os.MkdirAll(filepath.Join(e.cfgDir, "credentials"), 0o700))
	ring, err := keys.GenerateKeyring(1)
	require.NoError(t, err)
	e.keyringPath = filepath.Join(e.cfgDir, "credentials", "dhow-keyring")
	require.NoError(t, keys.CreateKeyringFile(e.keyringPath, ring))
	e.secretKey = randomHex(t, 32)
	require.NoError(t, os.WriteFile(filepath.Join(e.cfgDir, "dhow.env"), []byte("DHOW_SECRET_KEY="+e.secretKey+"\n"), 0o600))
	provider, err := keys.NewFileProvider(ring)
	require.NoError(t, err)
	manager := keys.NewManager(pool, provider, slog.New(slog.DiscardHandler))
	_, err = manager.Register(ctx)
	require.NoError(t, err)
	e.sealed, err = manager.Envelope().Seal(ctx, keys.InstanceOwner(), sealLabel, []byte("row"), []byte(sealedText))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `CREATE TABLE "BackupMarker" ("Note" TEXT NOT NULL)`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO "BackupMarker" ("Note") VALUES ($1)`, markerText)
	require.NoError(t, err)
	e.keyBytes = make([]byte, backup.KeySize)
	_, err = rand.Read(e.keyBytes)
	require.NoError(t, err)
	e.keyFile = filepath.Join(root, "dhow-backup-key")
	require.NoError(t, os.WriteFile(e.keyFile, []byte(hex.EncodeToString(e.keyBytes)+"\n"), 0o600))
	e.outDir = filepath.Join(root, "var", "backups")
	e.workDir = filepath.Join(root, "var", "work")
	e.hostConfig = e.cfgDir
}

func (e *backupEnv) addNoise() {
	_, err := e.pool(e.srcURL).Exec(e.t.Context(), `CREATE TABLE "BackupNoise" ("Data" bytea NOT NULL)`)
	require.NoError(e.t, err)
	_, err = e.pool(e.srcURL).Exec(e.t.Context(), `INSERT INTO "BackupNoise" SELECT sha256((random()::text || g::text)::bytea) FROM generate_series(1, $1) g`, noiseRows)
	require.NoError(e.t, err)
}

func (e *backupEnv) host() backupHost {
	env := map[string]string{
		config.EnvDev: "true", config.EnvDatabaseURL: e.dbURL, config.EnvKeyringFile: e.keyringPath,
	}
	maps.Copy(env, e.extraEnv)
	return backupHost{
		Out: e.out, Getenv: func(k string) string { return env[k] },
		Now: func() time.Time { return e.now }, FreeBytes: e.freeBytes, ConfigDir: e.hostConfig,
	}
}

func (e *backupEnv) run(args ...string) (string, error) {
	e.t.Helper()
	e.out.Reset()
	err := runBackupWith(e.t.Context(), args, e.host())
	return e.out.String(), err
}

func (e *backupEnv) create(extra ...string) string {
	e.t.Helper()
	args := append([]string{"create", "--out", e.outDir, "--config", e.cfgDir, "--key-file", e.keyFile, "--pg-dump", e.pgDump}, extra...)
	out, err := e.run(args...)
	require.NoError(e.t, err)
	files, err := filepath.Glob(filepath.Join(e.outDir, "*"+backupExtension))
	require.NoError(e.t, err)
	require.NotEmpty(e.t, files, out)
	return files[len(files)-1]
}

func (e *backupEnv) restoreArgs(file string, extra ...string) []string {
	return append([]string{"restore", file, "--key-file", e.keyFile, "--pg-restore", e.pgRestore, "--work-dir", e.workDir}, extra...)
}

func hex32(b []byte) string { return hex.EncodeToString(b) }
