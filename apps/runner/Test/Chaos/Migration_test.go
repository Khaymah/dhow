//go:build chaos

package chaos_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	killAfterMigrations = 20
	migrationPollStep   = 50 * time.Millisecond
	migrationWait       = 3 * time.Minute
	slowDDLFunctionSQL  = `CREATE FUNCTION chaos_slow_ddl() RETURNS event_trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(0.2); END $$`
	slowDDLTriggerSQL   = `CREATE EVENT TRIGGER chaos_slow_ddl ON ddl_command_start EXECUTE FUNCTION chaos_slow_ddl()`
	dropSlowDDLSQL      = `DROP EVENT TRIGGER IF EXISTS chaos_slow_ddl`
	appliedCountSQL     = `SELECT count(*) FROM goose_db_version WHERE is_applied`
	latestVersionSQL    = `SELECT max(version_id) FROM goose_db_version WHERE is_applied`
	schemaShapeSQL      = `SELECT
	(SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'),
	(SELECT count(*) FROM pg_indexes WHERE schemaname = 'public'),
	(SELECT count(*) FROM pg_constraint c JOIN pg_namespace n ON n.oid = c.connamespace WHERE n.nspname = 'public'),
	(SELECT count(*) FROM pg_constraint c JOIN pg_namespace n ON n.oid = c.connamespace WHERE n.nspname = 'public' AND NOT c.convalidated),
	(SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_namespace n ON n.oid = c.relnamespace WHERE NOT i.indisvalid AND n.nspname = 'public')`
)

type schemaShape struct {
	Columns, Indexes, Constraints, Unvalidated, InvalidIndexes int64
}

func schemaShapeOf(dbURL string) (schemaShape, error) {
	var sh schemaShape
	err := scanRow(dbURL, schemaShapeSQL, &sh.Columns, &sh.Indexes, &sh.Constraints, &sh.Unvalidated, &sh.InvalidIndexes)
	return sh, err
}

func countApplied(dbURL string) (int64, error) {
	var n int64
	err := scanRow(dbURL, appliedCountSQL, &n)
	return n, err
}

func latestVersion(dbURL string) (int64, error) {
	var v int64
	err := scanRow(dbURL, latestVersionSQL, &v)
	return v, err
}

func (s *stack) spawnServerOn(dbURL, port, logName string) (*process, string, error) {
	public := "http://localhost:" + port
	env := append(s.serverEnv(), "DHOW_DATABASE_URL="+dbURL, "DHOW_LISTEN_ADDR=127.0.0.1:"+port, "DHOW_PUBLIC_URL="+public)
	p, err := spawn("server", filepath.Join(s.work, logName), env, nil, nil, filepath.Join(s.bin, "dhow-server"))
	return p, public + "/api/v1/health/ready", err
}

func waitApplied(t *testing.T, dbURL string, atLeast int64, exited <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(migrationWait)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			t.Fatal("the server exited before the migrations were half way")
		default:
		}
		if n, err := countApplied(dbURL); err == nil && n >= atLeast {
			return
		}
		time.Sleep(migrationPollStep)
	}
	t.Fatalf("fewer than %d migrations were applied within %s", atLeast, migrationWait)
}

func TestKillingTheServerInTheMiddleOfAMigrationStopsClosedAndTheNextStartFinishesIt(t *testing.T) {
	ensureUp(t)
	s := shared.stack
	name := "dhow_midmigration_" + randomHex(4)
	require.NoError(t, recreateDatabase(s.dbURL, name))
	dbURL, err := urlForDatabase(s.dbURL, name)
	require.NoError(t, err)
	t.Cleanup(func() { _ = dropDatabase(s.dbURL, name) })
	require.NoError(t, execSQL(dbURL, slowDDLFunctionSQL))
	require.NoError(t, execSQL(dbURL, slowDDLTriggerSQL))
	port, err := freePort()
	require.NoError(t, err)

	p, readyURL, err := s.spawnServerOn(dbURL, port, name+".log")
	require.NoError(t, err)
	t.Cleanup(p.kill9)
	waitApplied(t, dbURL, killAfterMigrations, p.done)
	assert.NotEqual(t, 200, statusOf(readyURL), "the server is not ready while it migrates")
	p.kill9()
	require.NoError(t, execSQL(dbURL, dropSlowDDLSQL))
	killedAt, err := countApplied(dbURL)
	require.NoError(t, err)

	p, readyURL, err = s.spawnServerOn(dbURL, port, name+".log")
	require.NoError(t, err)
	t.Cleanup(p.kill9)
	require.NoError(t, waitReady(readyURL, migrationWait, p.done), "the next start finishes the migrations")
	assertMigratedLikeTheMainDatabase(t, dbURL, killedAt)
}

func assertMigratedLikeTheMainDatabase(t *testing.T, dbURL string, killedAt int64) {
	t.Helper()
	applied, err := countApplied(dbURL)
	require.NoError(t, err)
	assert.Greater(t, applied, killedAt, fmt.Sprintf("the kill came with %d migrations applied, so it was in the middle of the run", killedAt))
	got, err := latestVersion(dbURL)
	require.NoError(t, err)
	want, err := latestVersion(shared.stack.dbURL)
	require.NoError(t, err)
	assert.Equal(t, want, got, "the last migration is the same as on a database that was never interrupted")
	shape, err := schemaShapeOf(dbURL)
	require.NoError(t, err)
	wantShape, err := schemaShapeOf(shared.stack.dbURL)
	require.NoError(t, err)
	assert.Equal(t, wantShape, shape, "no column, index or constraint is missing or half made")
	assert.Zero(t, shape.InvalidIndexes, "no invalid index is left by the killed run")
}
