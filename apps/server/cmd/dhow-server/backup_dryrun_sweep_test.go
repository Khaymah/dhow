package main

import (
	"context"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
)

func TestTheStopSignalsIncludeHangUp(t *testing.T) {
	ctx, stop := signal.NotifyContext(t.Context(), stopSignals()...)
	defer stop()
	require.NoError(t, syscall.Kill(syscall.Getpid(), syscall.SIGHUP))
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("a hang up did not stop the command")
	}
}

func TestTheAgeOfATemporaryDatabaseComesFromItsComment(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	age, ok := tempDatabaseAge(tempDatabaseStamp+"2026-12-01T12:00:00Z", now)
	require.True(t, ok)
	assert.Equal(t, 48*time.Hour, age)
	for _, comment := range []string{"", "something else", tempDatabaseStamp + "yesterday", tempDatabaseStamp} {
		_, ok := tempDatabaseAge(comment, now)
		assert.False(t, ok, comment)
	}
}

func (e *backupEnv) leftoverDatabase(suffix, comment string) string {
	e.t.Helper()
	name := tempDatabasePrefix + suffix
	quoted := pgx.Identifier{name}.Sanitize()
	_, err := e.admin.Exec(e.t.Context(), "CREATE DATABASE "+quoted)
	require.NoError(e.t, err)
	e.t.Cleanup(func() {
		_, dropErr := e.admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)")
		require.NoError(e.t, dropErr)
	})
	if comment != "" {
		_, err = e.admin.Exec(e.t.Context(), "COMMENT ON DATABASE "+quoted+" IS '"+comment+"'")
		require.NoError(e.t, err)
	}
	return name
}

func TestADryRunDropsOnlyOldLeftoverDatabasesAndStampsItsOwn(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	old := e.leftoverDatabase("aaaaaaaaaaaaaaa1", tempDatabaseStamp+e.now.Add(-48*time.Hour).Format(time.RFC3339))
	fresh := e.leftoverDatabase("aaaaaaaaaaaaaaa2", tempDatabaseStamp+e.now.Add(-time.Hour).Format(time.RFC3339))
	unstamped := e.leftoverDatabase("aaaaaaaaaaaaaaa3", "")
	foreign := tempDatabasePrefix + "not-ours"
	_, err := e.admin.Exec(t.Context(), "CREATE DATABASE "+pgx.Identifier{foreign}.Sanitize())
	require.NoError(t, err)
	t.Cleanup(func() {
		_, dropErr := e.admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{foreign}.Sanitize()+" WITH (FORCE)")
		require.NoError(t, dropErr)
	})
	_, err = e.admin.Exec(t.Context(), "COMMENT ON DATABASE "+pgx.Identifier{foreign}.Sanitize()+" IS '"+tempDatabaseStamp+"2020-01-01T00:00:00Z'")
	require.NoError(t, err)
	var comment string
	e.migrator = func(pool *pgxpool.Pool, bin migrations.Binary) (*migrations.Migrator, error) {
		if err := pool.QueryRow(e.t.Context(), "SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname = current_database()").Scan(&comment); err != nil {
			return nil, err
		}
		return migrations.NewMigrator(pool, bin)
	}

	_, err = e.dryRun()
	require.NoError(t, err, e.out.String())

	assert.Contains(t, e.out.String(), "Dropped an old temporary database: "+old)
	assert.NotContains(t, e.out.String(), fresh)
	assert.Contains(t, e.out.String(), "Left alone: "+unstamped+" is a leftover temporary database without a creation date")
	assert.Contains(t, e.out.String(), "DROP DATABASE \""+unstamped+"\" WITH (FORCE)")
	assert.NotContains(t, e.out.String(), "Left alone: "+fresh)
	assert.NotContains(t, e.out.String(), foreign, "a name that is not ours is never mentioned")
	assert.ElementsMatch(t, []string{fresh, unstamped, foreign}, e.tempDatabases(), "only the old stamped database was dropped")
	assert.Equal(t, tempDatabaseStamp+e.now.Format(time.RFC3339), comment, "the copy is stamped when it is created")
}
