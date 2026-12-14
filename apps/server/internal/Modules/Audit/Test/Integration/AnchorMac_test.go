package integration_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	retention "github.com/Khaymah/dhow/apps/server/internal/Database/Retention"
)

const enablePurge = `SELECT set_config('dhow.audit_purge', 'on', true)`

func (f *pruneFixture) prunedFixture(t *testing.T) {
	t.Helper()
	f.seed(t, 3, 2, f.org)
	f.prune(t, 2)
	require.True(t, f.verify(t).Valid)
}

func (f *pruneFixture) asTheApplication(t *testing.T, statements ...string) {
	t.Helper()
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	for _, s := range statements {
		_, err := tx.Exec(ctx, s)
		require.NoError(t, err)
	}
	require.NoError(t, tx.Commit(ctx))
}

func (f *pruneFixture) anchorMac(t *testing.T, pool *pgxpool.Pool) (version int32, mac []byte) {
	t.Helper()
	require.NoError(t, pool.QueryRow(context.Background(),
		`SELECT "MacKeyVersion", "Mac" FROM "AuditAnchors" WHERE "ChainKey" = $1`, "org:"+f.org.String()).Scan(&version, &mac))
	return version, mac
}

func TestALegitimatePruneSignsTheAnchorWithTheActiveKey(t *testing.T) {
	f := newPruneFixture(t)
	f.prunedFixture(t)
	version, mac := f.anchorMac(t, f.pool)
	assert.EqualValues(t, 1, version)
	assert.Len(t, mac, 32)
}

func TestAForgedAnchorIsReportedLikeABrokenChain(t *testing.T) {
	tests := []struct {
		name  string
		forge func(t *testing.T, f *pruneFixture)
	}{
		{"a free LastSeq with the old MAC", func(t *testing.T, f *pruneFixture) {
			f.asTheApplication(t, enablePurge, `UPDATE "AuditAnchors" SET "LastSeq" = "LastSeq" + 1`)
		}},
		{"a wrong MAC", func(t *testing.T, f *pruneFixture) {
			f.asTheApplication(t, enablePurge, `UPDATE "AuditAnchors" SET "LastSeq" = "LastSeq" + 1, "Mac" = sha256('guess')`)
		}},
		{"a MAC under a version the keyring does not have", func(t *testing.T, f *pruneFixture) {
			f.asTheApplication(t, enablePurge, `UPDATE "AuditAnchors" SET "MacKeyVersion" = 9`)
		}},
		{"a missing MAC", func(t *testing.T, f *pruneFixture) {
			f.tamperAnchors(t, `UPDATE "AuditAnchors" SET "Mac" = NULL, "MacKeyVersion" = NULL`)
		}},
		{"a hash that points elsewhere", func(t *testing.T, f *pruneFixture) {
			f.tamperAnchors(t, `UPDATE "AuditAnchors" SET "LastHash" = sha256('forged')`)
		}},
		{"a pruned count that was changed", func(t *testing.T, f *pruneFixture) {
			f.tamperAnchors(t, `UPDATE "AuditAnchors" SET "PrunedCount" = "PrunedCount" + 1`)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newPruneFixture(t)
			f.prunedFixture(t)
			tt.forge(t, f)
			res := f.verify(t)
			assert.False(t, res.Valid)
			assert.Zero(t, res.Checked)
		})
	}
}

func TestAMacFromAnotherChainDoesNotVerify(t *testing.T) {
	f := newPruneFixture(t)
	other := newOrg(t, f.pool, "globex")
	f.seed(t, 3, 2, f.org)
	f.seed(t, 3, 2, other)
	f.prune(t, 2)
	require.True(t, f.verify(t).Valid)

	f.asTheApplication(t, enablePurge, `UPDATE "AuditAnchors" a SET "Mac" = b."Mac", "MacKeyVersion" = b."MacKeyVersion"
		FROM "AuditAnchors" b WHERE a."ChainKey" = 'org:`+f.org.String()+`' AND b."ChainKey" = 'org:`+other.String()+`'`)
	assert.False(t, f.verify(t).Valid)
}

func TestAnAnchorIsRefusedWhenTheServiceHasNoKeys(t *testing.T) {
	f := newPruneFixture(t)
	f.prunedFixture(t)
	f.service.WithAnchorKeys(nil)
	assert.False(t, f.verify(t).Valid)
}

func TestThePurgeDoesNotExtendAnAnchorThatFailsItsCheck(t *testing.T) {
	f := newPruneFixture(t)
	f.prunedFixture(t)
	f.asTheApplication(t, enablePurge, `UPDATE "AuditAnchors" SET "LastSeq" = "LastSeq" + 1`)
	later := f.base.Add(100 * day)
	runner := retention.New(retention.Options{
		Pool: f.pool, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return later },
		AuditDays: config.AuditRetentionDefault, Anchors: f.keys, Batch: 10, MaxBatches: 10,
	})
	before := f.countEvents(context.Background(), t, &f.org)
	_, err := runner.Run(context.Background())
	require.ErrorIs(t, err, retention.ErrAuditAnchorUntrusted)
	assert.Equal(t, before, f.countEvents(context.Background(), t, &f.org))
	assert.False(t, f.verify(t).Valid)
}

func TestAnAnchorKeepsVerifyingAcrossAKeyRotation(t *testing.T) {
	f := newPruneFixture(t)
	f.prunedFixture(t)

	f.keys.Activate(2)
	assert.True(t, f.verify(t).Valid, "an anchor signed under the old key still verifies while that key is in the keyring")

	f.seed(t, 2, 0, f.org)
	f.prune(t, 10)
	version, _ := f.anchorMac(t, f.pool)
	assert.EqualValues(t, 2, version, "the next prune extends the anchor and signs it with the active key")
	assert.True(t, f.verify(t).Valid)
}

func TestRekeySignsAnchorsAgainSoTheOldKeyCanBeDiscarded(t *testing.T) {
	f := newPruneFixture(t)
	f.prunedFixture(t)
	f.keys.Activate(2)

	withoutOld := f.keys.Dropping(t, 1)
	withoutOld.Activate(2)
	f.service.WithAnchorKeys(withoutOld)
	assert.False(t, f.verify(t).Valid, "a discarded key leaves an anchor nobody can check")

	f.service.WithAnchorKeys(f.keys)
	report, err := f.runner(10).ResignAuditAnchors(context.Background())
	require.NoError(t, err)
	assert.Equal(t, retention.ResignReport{Signed: 1}, report)
	version, _ := f.anchorMac(t, f.pool)
	assert.EqualValues(t, 2, version)

	f.service.WithAnchorKeys(withoutOld)
	assert.True(t, f.verify(t).Valid)

	again, err := f.runner(10).ResignAuditAnchors(context.Background())
	require.NoError(t, err)
	assert.Equal(t, retention.ResignReport{}, again)
}

func TestSigningAgainNeverBlessesAForgedAnchor(t *testing.T) {
	f := newPruneFixture(t)
	f.prunedFixture(t)
	f.asTheApplication(t, enablePurge, `UPDATE "AuditAnchors" SET "LastSeq" = "LastSeq" + 1`)
	f.keys.Activate(2)

	report, err := f.runner(10).ResignAuditAnchors(context.Background())
	require.NoError(t, err)
	assert.Equal(t, retention.ResignReport{Skipped: 1}, report)
	version, _ := f.anchorMac(t, f.pool)
	assert.EqualValues(t, 1, version)
	assert.False(t, f.verify(t).Valid)
}
