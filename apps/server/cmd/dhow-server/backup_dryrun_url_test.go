package main

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
)

func TestADryRunAddressMayNotNameAnotherDatabaseThroughItsQuery(t *testing.T) {
	base := "postgres://dhow:" + testRolePassword + "@db:5432/dhow?sslmode=require&"
	refused := []string{"dbname=x", "DBNAME=x", "Service=x", "servicefile=/f", "SERVICEFILE=/f", "sslmode=require&dbname=a&dbname=b", "port=1&dbname=zz-marker-value"}
	for _, query := range refused {
		err := checkDryRunURL(base + query)
		require.ErrorIs(t, err, errDryRunURLQuery, query)
		assert.NotContains(t, err.Error(), testRolePassword)
		assert.NotContains(t, err.Error(), "zz-marker-value")
	}
	allowed := []string{"host=/var/run/postgresql&port=5432", "Host=localhost", "hostaddr=10.0.0.1", "user=bob", "passfile=/p", "connect_timeout=5", "host=a&host=b", "dbnames=x"}
	for _, query := range allowed {
		require.NoError(t, checkDryRunURL(base+query), query)
	}
	require.ErrorIs(t, checkDryRunURL("mysql://x/y"), errDatabaseDB)
	assert.NotContains(t, errDryRunURLQuery.Error(), "hostaddr")
	assert.Contains(t, errDryRunURLQuery.Error(), "dbname, service or servicefile")
}

func TestTheLiveRoleIsReadFromTheParsedConnection(t *testing.T) {
	for raw, want := range map[string]string{
		"postgres://dhow:x@db/dhow":                          "dhow",
		"postgres://db/dhow?user=bob":                        "bob",
		"postgres:///dhow?host=/var/run/postgresql&user=ann": "ann",
	} {
		got, err := liveRole(raw)
		require.NoError(t, err, raw)
		assert.Equal(t, want, got, raw)
	}
	withName, err := withDatabaseName("postgres://db/dhow?user=bob&host=/s", "dhow_dryrun_0123456789abcdef")
	require.NoError(t, err)
	cfg, err := pgx.ParseConfig(withName)
	require.NoError(t, err)
	assert.Equal(t, "dhow_dryrun_0123456789abcdef", cfg.Database, "the path is the only thing that names the database")
	assert.Equal(t, "bob", cfg.User)
}

func TestDryRunWorksWithTheNativeInstallersAddressShape(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	cfg, err := pgxpool.ParseConfig(e.srcURL)
	require.NoError(t, err)
	e.dbURL = fmt.Sprintf("postgres://dhow:%s@/%s?host=%s&port=%d&sslmode=disable", e.password, e.srcName, cfg.ConnConfig.Host, cfg.ConnConfig.Port)
	e.withExtraMigration("CREATE TABLE \"NativeShape\" (\"Id\" int);\n")
	var facts copyFacts
	inner := e.migrator
	e.migrator = func(pool *pgxpool.Pool, bin migrations.Binary) (*migrations.Migrator, error) {
		if err := pool.QueryRow(e.t.Context(), "SELECT current_database()").Scan(&facts.database); err != nil {
			return nil, err
		}
		return inner(pool, bin)
	}
	before := e.countRows("BackupMarker")
	out, err := e.dryRun()
	require.NoError(t, err, out)
	assert.Regexp(t, reTempDatabase, facts.database, "the migrations ran in the temporary database")
	assert.Contains(t, e.out.String(), "every pending migration applied to the copy")
	assert.Equal(t, before, e.countRows("BackupMarker"))
	var exists bool
	require.NoError(t, e.pool(e.srcURL).QueryRow(t.Context(), `SELECT to_regclass('"NativeShape"') IS NOT NULL`).Scan(&exists))
	assert.False(t, exists, "the live database is untouched")
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunRefusesAServiceInTheAddress(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	e.dbURL = e.srcURL + "&service=other"
	_, err := e.dryRun()
	require.ErrorIs(t, err, errDryRunURLQuery)
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunRefusesALiveAddressThatNamesTheDatabaseInItsQuery(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	e.dbURL = e.srcURL + "&dbname=" + e.srcName
	_, err := e.dryRun()
	require.ErrorIs(t, err, errDryRunURLQuery)
	assert.Equal(t, exitDryRunCreate, exitCode(err))
	assert.NotContains(t, err.Error(), e.password)
	assert.Empty(t, e.tempDatabases())

	e.dbURL = e.srcURL
	_, err = e.dryRun("--admin-url-file", e.adminFile(e.srcURL+"&dbname="+e.srcName))
	require.ErrorIs(t, err, errDryRunURLQuery)
	assert.Empty(t, e.tempDatabases())
}

func TestTheDryRunChecksWhichDatabaseAConnectionReached(t *testing.T) {
	e := newBackupEnv(t)
	require.NoError(t, requireAddressReaches(t.Context(), e.srcURL, e.srcName))
	require.ErrorIs(t, requireAddressReaches(t.Context(), e.srcURL, e.dstName), errDryRunWrongDB)
	require.ErrorIs(t, requireConnectedTo(t.Context(), e.pool(e.srcURL), e.dstName), errDryRunWrongDB)
	require.NoError(t, requireConnectedTo(t.Context(), e.pool(e.srcURL), e.srcName))
}
