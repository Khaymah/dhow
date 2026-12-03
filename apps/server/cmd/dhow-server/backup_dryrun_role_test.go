package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
)

const testRolePassword = "plain-test-pw"

type copyFacts struct {
	user        string
	database    string
	owner       string
	tableOwners []string
	intruder    error
	intruderIn  bool
}

func (e *backupEnv) newRole(attributes string) string {
	e.t.Helper()
	role := "bk_role_" + randomHex(e.t, 4)
	_, err := e.admin.Exec(e.t.Context(), fmt.Sprintf("CREATE ROLE %s LOGIN %s PASSWORD '%s'", pgx.Identifier{role}.Sanitize(), attributes, testRolePassword))
	require.NoError(e.t, err)
	e.t.Cleanup(func() {
		_, dropErr := e.admin.Exec(context.Background(), "DROP ROLE IF EXISTS "+pgx.Identifier{role}.Sanitize())
		require.NoError(e.t, dropErr)
	})
	return role
}

func (e *backupEnv) adminFile(adminURL string) string {
	e.t.Helper()
	path := filepath.Join(e.t.TempDir(), "admin-url")
	require.NoError(e.t, os.WriteFile(path, []byte(adminURL+"\n"), 0o600))
	return path
}

func (e *backupEnv) recordingRestore(record string) {
	e.t.Helper()
	script := filepath.Join(e.t.TempDir(), "record-restore.sh")
	body := "#!/bin/sh\n{ printf 'PW=%s\\n' \"$PGPASSWORD\"; for a in \"$@\"; do printf 'ARG=%s\\n' \"$a\"; done; } >> " + record + "\nexec \"$@\"\n"
	require.NoError(e.t, os.WriteFile(script, []byte(body), 0o700)) //nolint:gosec // The test needs an executable script.
	e.pgRestore = script + " " + e.pgRestore
}

func (e *backupEnv) watchingMigrator(facts *copyFacts, intruderURL func(name string) string) {
	e.t.Helper()
	e.migrator = func(pool *pgxpool.Pool, bin migrations.Binary) (*migrations.Migrator, error) {
		ctx := e.t.Context()
		const factsSQL = "SELECT current_user, current_database(), (SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database())"
		if err := pool.QueryRow(ctx, factsSQL).Scan(&facts.user, &facts.database, &facts.owner); err != nil {
			return nil, err
		}
		rows, err := pool.Query(ctx, "SELECT DISTINCT tableowner FROM pg_tables WHERE schemaname = 'public'")
		if err != nil {
			return nil, err
		}
		if facts.tableOwners, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return nil, err
		}
		if intruderURL != nil {
			conn, connErr := pgx.Connect(ctx, intruderURL(facts.database))
			facts.intruder = connErr
			facts.intruderIn = connErr == nil
			if connErr == nil {
				if err := conn.Close(ctx); err != nil {
					return nil, err
				}
			}
		}
		return migrations.NewMigrator(pool, bin)
	}
}

func TestDryRunRestoresAndMigratesAsTheLiveRoleAndNeverAsTheAdmin(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	role := e.newRole("NOCREATEDB")
	live, err := withUser(e.srcURL, role, testRolePassword)
	require.NoError(t, err)
	e.dbURL = live
	record := filepath.Join(t.TempDir(), "record")
	e.recordingRestore(record)
	var facts copyFacts
	e.watchingMigrator(&facts, nil)

	_, err = e.dryRun("--admin-url-file", e.adminFile(e.srcURL))
	require.NoError(t, err, e.out.String())

	assert.Equal(t, role, facts.user, "the migrator connects as the live role")
	assert.Equal(t, role, facts.owner, "the temporary database belongs to the live role")
	assert.Regexp(t, reTempDatabase, facts.database)
	assert.Equal(t, []string{role}, facts.tableOwners, "the restored objects belong to the live role")
	recorded, readErr := os.ReadFile(record)
	require.NoError(t, readErr)
	assert.Contains(t, string(recorded), "PW="+testRolePassword+"\n", "pg_restore gets the password of the live role")
	assert.NotContains(t, string(recorded), "PW="+e.password+"\n")
	assert.Contains(t, string(recorded), "ARG=--dbname=postgres://"+role+"@")
	assert.Empty(t, e.tempDatabases())
}

func TestDryRunHidesTheTemporaryDatabaseFromOtherRoles(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	role := e.newRole("NOCREATEDB")
	other := e.newRole("NOCREATEDB")
	live, err := withUser(e.srcURL, role, testRolePassword)
	require.NoError(t, err)
	e.dbURL = live
	var facts copyFacts
	e.watchingMigrator(&facts, func(name string) string {
		raw, urlErr := withUser(databaseURL(t, e.srcURL, name), other, testRolePassword)
		require.NoError(t, urlErr)
		return raw
	})

	_, err = e.dryRun("--admin-url-file", e.adminFile(e.srcURL))
	require.NoError(t, err, e.out.String())
	assert.False(t, facts.intruderIn, "another role cannot connect to the copy")
	require.Error(t, facts.intruder)
	assert.Contains(t, facts.intruder.Error(), "permission denied")
}

func TestDryRunSaysWhatToGrantWhenTheAdminMayNotOwnTheCopyForTheLiveRole(t *testing.T) {
	e := newBackupEnv(t)
	e.create()
	role := e.newRole("NOCREATEDB")
	live, err := withUser(e.srcURL, role, testRolePassword)
	require.NoError(t, err)
	e.dbURL = live
	creator := e.newRole("CREATEDB")
	creatorURL, err := withUser(e.srcURL, creator, testRolePassword)
	require.NoError(t, err)
	adminFile := e.adminFile(creatorURL)

	_, err = e.dryRun("--admin-url-file", adminFile)
	require.ErrorIs(t, err, errDryRunAdminRights)
	assert.Equal(t, exitDryRunCreate, exitCode(err))
	assert.Contains(t, err.Error(), "member of the Dhow database user")
	assert.Empty(t, e.tempDatabases())

	_, err = e.admin.Exec(t.Context(), fmt.Sprintf("GRANT %s TO %s", pgx.Identifier{role}.Sanitize(), pgx.Identifier{creator}.Sanitize()))
	require.NoError(t, err)
	_, err = e.dryRun("--admin-url-file", adminFile)
	require.NoError(t, err, e.out.String())
	assert.Empty(t, e.tempDatabases())
}
