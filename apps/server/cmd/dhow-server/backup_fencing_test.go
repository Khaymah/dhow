package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	issueTokensSQL = `SELECT max(nextval('"FencingTokens"')) FROM generate_series(1, $1)`
	lastTokenSQL   = `SELECT pg_sequence_last_value('"FencingTokens"'::regclass)`
	setTokenSQL    = `SELECT setval('"FencingTokens"', $1)`
	tokensBefore   = 3
	tokensAfter    = 50
)

func (e *backupEnv) issueTokens(pool *pgxpool.Pool, n int) int64 {
	e.t.Helper()
	var last int64
	require.NoError(e.t, pool.QueryRow(e.t.Context(), issueTokensSQL, n).Scan(&last))
	return last
}

func (e *backupEnv) lastToken(pool *pgxpool.Pool) int64 {
	e.t.Helper()
	var last int64
	require.NoError(e.t, pool.QueryRow(e.t.Context(), lastTokenSQL).Scan(&last))
	return last
}

func (e *backupEnv) restoreOverSource(file string) {
	e.t.Helper()
	target := filepath.Join(e.t.TempDir(), "restored")
	out, err := e.run(e.restoreArgs(file, "--config-target", target, "--force", "--confirm", "replace-"+e.srcName)...)
	require.NoError(e.t, err, out)
}

func TestRestoreMovesTheFencingSequenceAboveEveryTokenIssuedBefore(t *testing.T) {
	e := newBackupEnv(t)
	pool := e.pool(e.srcURL)
	e.issueTokens(pool, tokensBefore)
	file := e.create()
	issued := e.issueTokens(pool, tokensAfter)
	require.Greater(t, issued, int64(tokensBefore))

	e.restoreOverSource(file)

	assert.Greater(t, e.issueTokens(e.pool(e.srcURL), 1), issued, "the first token after a restore is above every token issued before it")
}

func TestEachRestoreOfTheSameBackupLandsHigherThanTheLast(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()

	e.restoreOverSource(file)
	first := e.lastToken(e.pool(e.srcURL))
	e.restoreOverSource(file)
	second := e.lastToken(e.pool(e.srcURL))

	assert.Greater(t, first, int64(tokensBefore))
	assert.Greater(t, second, first)
}

func TestRestoreKeepsARestoredSequenceThatIsAlreadyHigherThanTheClock(t *testing.T) {
	e := newBackupEnv(t)
	high := int64(math.MaxInt64 / 2)
	_, err := e.pool(e.srcURL).Exec(t.Context(), setTokenSQL, high)
	require.NoError(t, err)
	file := e.create()

	e.restoreOverSource(file)

	assert.Equal(t, high, e.lastToken(e.pool(e.srcURL)))
}

func TestAdvancingTheFencingSequenceFailsClosedWhenTheDatabaseCannotBeReached(t *testing.T) {
	e := newBackupEnv(t)
	pool, err := pgxpool.New(t.Context(), e.srcURL)
	require.NoError(t, err)
	pool.Close()

	_, err = advanceFencingTokens(t.Context(), pool, e.now)

	require.ErrorIs(t, err, errFencingAdvance)
	assert.Equal(t, exitFencingAdvance, exitCode(asBackupError(err)))
}
