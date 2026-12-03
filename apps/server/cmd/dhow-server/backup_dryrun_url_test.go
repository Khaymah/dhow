package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestADryRunAddressMayNotRedirectTheConnectionThroughItsQuery(t *testing.T) {
	for _, key := range []string{"dbname", "host", "hostaddr", "port", "service", "servicefile", "user", "passfile", "DBNAME", "Host"} {
		err := checkDryRunURL("postgres://dhow:" + testRolePassword + "@db:5432/dhow?sslmode=require&" + key + "=zz-marker-value")
		require.ErrorIs(t, err, errDryRunURLQuery, key)
		assert.NotContains(t, err.Error(), testRolePassword)
		assert.NotContains(t, err.Error(), "zz-marker-value")
	}
	require.NoError(t, checkDryRunURL("postgres://dhow@db:5432/dhow?sslmode=require&connect_timeout=5"))
	require.ErrorIs(t, checkDryRunURL("mysql://x/y"), errDatabaseDB)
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
