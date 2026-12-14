package integration_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	retention "github.com/Khaymah/dhow/apps/server/internal/Database/Retention"
	dbtest "github.com/Khaymah/dhow/apps/server/internal/Database/Testing"
	audit "github.com/Khaymah/dhow/apps/server/internal/Modules/Audit"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Audit/Models"
)

const day = 24 * time.Hour

type pruneFixture struct {
	pool    *pgxpool.Pool
	service *audit.Service
	org     uuid.UUID
	clock   *time.Time
	base    time.Time
}

func newPruneFixture(t *testing.T) *pruneFixture {
	t.Helper()
	pool := dbtest.NewPool(t)
	base := time.Now().UTC().Truncate(time.Microsecond)
	f := &pruneFixture{pool: pool, base: base, clock: new(time.Time), org: newOrg(t, pool, "acme")}
	f.service = audit.NewService(pool, slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return *f.clock })
	return f
}

func (f *pruneFixture) recordAt(t *testing.T, age time.Duration, action string, orgs ...uuid.UUID) {
	t.Helper()
	*f.clock = f.base.Add(-age)
	err := f.service.Handle(context.Background(), audited(action, orgs...))
	require.NoError(t, err)
}

func (f *pruneFixture) seed(t *testing.T, old, recent int, orgs ...uuid.UUID) {
	t.Helper()
	for i := range old {
		f.recordAt(t, 100*day-time.Duration(i)*time.Minute, fmt.Sprintf("test.old%d", i), orgs...)
	}
	for i := range recent {
		f.recordAt(t, 10*day-time.Duration(i)*time.Minute, fmt.Sprintf("test.recent%d", i), orgs...)
	}
}

func (f *pruneFixture) runner(batch int) *retention.Runner {
	base := f.base
	return retention.New(retention.Options{
		Pool: f.pool, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return base },
		AuditDays: config.AuditRetentionDefault, Batch: batch, MaxBatches: 100,
	})
}

func (f *pruneFixture) prune(t *testing.T, batch int) retention.Report {
	t.Helper()
	report, err := f.runner(batch).Run(context.Background())
	require.NoError(t, err)
	require.True(t, report.Ran)
	return report
}

func (f *pruneFixture) countEvents(ctx context.Context, t *testing.T, org *uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(ctx,
		`SELECT count(*) FROM "AuditEvents" WHERE "OrganizationId" IS NOT DISTINCT FROM $1`, org).Scan(&n))
	return n
}

func (f *pruneFixture) verify(t *testing.T) models.VerifyResult {
	t.Helper()
	res, err := f.service.Verify(context.Background(), f.org)
	require.NoError(t, err)
	return res
}

func TestPruneDeletesOldEventsInBatchesAndKeepsNewerOnes(t *testing.T) {
	tests := []struct {
		name        string
		old, recent int
		batch       int
		wantBatches int
	}{
		{"several batches with a short last one", 7, 3, 3, 3},
		{"an exact multiple of the batch size", 6, 2, 3, 3},
		{"everything fits one batch", 4, 4, 10, 1},
		{"nothing is old enough", 0, 5, 3, 0},
		{"every event is old", 5, 0, 2, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newPruneFixture(t)
			f.seed(t, tt.old, tt.recent, f.org)

			report := f.prune(t, tt.batch)
			assert.EqualValues(t, tt.old, report.Deleted["AuditEvents"])
			assert.Equal(t, tt.wantBatches, report.Batches["AuditEvents"])
			assert.Equal(t, tt.recent, f.countEvents(context.Background(), t, &f.org))

			res := f.verify(t)
			assert.True(t, res.Valid, "the chain verifies from the anchor")
			assert.Equal(t, tt.recent, res.Checked)

			var anchors, pruned int
			require.NoError(t, f.pool.QueryRow(context.Background(),
				`SELECT count(*), COALESCE(sum("PrunedCount"), 0) FROM "AuditAnchors"`).Scan(&anchors, &pruned))
			assert.Equal(t, min(tt.old, 1), anchors, "one anchor per pruned chain")
			assert.Equal(t, tt.old, pruned)

			again := f.prune(t, tt.batch)
			assert.Zero(t, again.Deleted["AuditEvents"], "a second run has nothing to do")
			assert.True(t, f.verify(t).Valid)
		})
	}
}

func TestPrunedChainsKeepGrowingFromTheAnchor(t *testing.T) {
	tests := []struct {
		name   string
		recent int
	}{
		{"events remain after the prune", 2},
		{"the chain is empty after the prune", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newPruneFixture(t)
			f.seed(t, 4, tt.recent, f.org)
			f.prune(t, 2)
			f.recordAt(t, time.Minute, "test.after", f.org)
			f.recordAt(t, 0, "test.after2", f.org)

			res := f.verify(t)
			assert.True(t, res.Valid)
			assert.Equal(t, tt.recent+2, res.Checked)

			f.prune(t, 2)
			f.recordAt(t, 0, "test.after3", f.org)
			assert.True(t, f.verify(t).Valid)
		})
	}
}

func TestPruneTouchesOnlyChainsWithOldEvents(t *testing.T) {
	f := newPruneFixture(t)
	other := newOrg(t, f.pool, "globex")
	f.seed(t, 3, 1, f.org)
	f.seed(t, 0, 4, other)
	f.recordAt(t, 120*day, "system.old")
	f.recordAt(t, 5*day, "system.recent")

	report := f.prune(t, 2)
	assert.EqualValues(t, 4, report.Deleted["AuditEvents"])
	assert.Equal(t, 1, f.countEvents(context.Background(), t, &f.org))
	assert.Equal(t, 4, f.countEvents(context.Background(), t, &other))
	assert.Equal(t, 1, f.countEvents(context.Background(), t, nil))

	res, err := f.service.Verify(context.Background(), other)
	require.NoError(t, err)
	assert.True(t, res.Valid)
	assert.Equal(t, 4, res.Checked)

	var anchored []string
	rows, err := f.pool.Query(context.Background(), `SELECT "ChainKey" FROM "AuditAnchors" ORDER BY "ChainKey"`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var k string
		require.NoError(t, rows.Scan(&k))
		anchored = append(anchored, k)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"instance", "org:" + f.org.String()}, anchored)
}

func TestPruneStopsAtTheFirstEventThatIsNotOldEnough(t *testing.T) {
	f := newPruneFixture(t)
	f.recordAt(t, 100*day, "test.a", f.org)
	f.recordAt(t, 10*day, "test.b", f.org)
	f.recordAt(t, 99*day, "test.c", f.org)

	report := f.prune(t, 10)
	assert.EqualValues(t, 1, report.Deleted["AuditEvents"], "the chain stays a gapless suffix")
	assert.Equal(t, 2, f.countEvents(context.Background(), t, &f.org))
	assert.True(t, f.verify(t).Valid)
}

func TestTheDatabaseStillRefusesEverythingExceptThePrune(t *testing.T) {
	f := newPruneFixture(t)
	f.seed(t, 2, 2, f.org)
	f.prune(t, 1)
	f.recordAt(t, 200*day, "test.ancient", newOrg(t, f.pool, "initech"))
	ctx := context.Background()
	const enable = `SELECT set_config('dhow.audit_purge', 'on', true)`
	tests := []struct {
		name       string
		statements []string
	}{
		{"delete without the purge setting", []string{`DELETE FROM "AuditEvents"`}},
		{"delete with the setting but without an anchor", []string{enable, `DELETE FROM "AuditEvents" WHERE "CreatedAt" < now() - interval '150 days'`}},
		{"delete of a recent event with the setting", []string{enable, `DELETE FROM "AuditEvents" WHERE "CreatedAt" > now() - interval '30 days'`}},
		{"delete past the anchor", []string{enable, `DELETE FROM "AuditEvents" WHERE "OrganizationId" = (SELECT "OrganizationId" FROM "AuditAnchors" LIMIT 1) AND "CreatedAt" > now() - interval '90 days'`}},
		{"update with the setting", []string{enable, `UPDATE "AuditEvents" SET "Action" = 'x'`}},
		{"truncate with the setting", []string{enable, `TRUNCATE "AuditEvents"`}},
		{"a setting that is not on", []string{`SELECT set_config('dhow.audit_purge', 'yes', true)`, `DELETE FROM "AuditEvents"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := f.countEvents(ctx, t, nil) + f.countEvents(ctx, t, &f.org)
			tx, err := f.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(ctx) }()
			var last error
			for _, s := range tt.statements {
				if _, last = tx.Exec(ctx, s); last != nil {
					break
				}
			}
			require.Error(t, last)
			assert.Contains(t, last.Error(), "append-only")
			require.NoError(t, tx.Rollback(ctx))
			assert.Equal(t, before, f.countEvents(ctx, t, nil)+f.countEvents(ctx, t, &f.org))
		})
	}
}

func TestAnchorsCanOnlyBeWrittenByThePurge(t *testing.T) {
	f := newPruneFixture(t)
	f.seed(t, 2, 1, f.org)
	f.prune(t, 10)
	ctx := context.Background()
	const enable = `SELECT set_config('dhow.audit_purge', 'on', true)`
	tests := []struct {
		name       string
		statements []string
	}{
		{"insert without the setting", []string{`INSERT INTO "AuditAnchors" ("ChainKey", "LastSeq", "LastHash", "PrunedCount", "PrunedThrough") VALUES ('forged', 1, sha256('a'), 1, now())`}},
		{"update without the setting", []string{`UPDATE "AuditAnchors" SET "LastSeq" = "LastSeq" + 1`}},
		{"moving an anchor backwards", []string{enable, `UPDATE "AuditAnchors" SET "LastSeq" = 1`}},
		{"changing the chain of an anchor", []string{enable, `UPDATE "AuditAnchors" SET "ChainKey" = 'other', "LastSeq" = "LastSeq" + 1`}},
		{"delete", []string{enable, `DELETE FROM "AuditAnchors"`}},
		{"truncate", []string{enable, `TRUNCATE "AuditAnchors"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, err := f.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(ctx) }()
			var last error
			for _, s := range tt.statements {
				if _, last = tx.Exec(ctx, s); last != nil {
					break
				}
			}
			require.Error(t, last)
			assert.Contains(t, last.Error(), "AuditAnchors")
		})
	}
	assert.True(t, f.verify(t).Valid)
}

func TestTamperingAfterAPruneIsStillDetected(t *testing.T) {
	tests := []struct {
		name      string
		tamper    func(t *testing.T, f *pruneFixture, ids []uuid.UUID)
		wantBreak int
		wantCount int
	}{
		{
			name: "an edited remaining event",
			tamper: func(t *testing.T, f *pruneFixture, ids []uuid.UUID) {
				f.tamperEvents(t, `UPDATE "AuditEvents" SET "Ip" = '198.51.100.99' WHERE "Id" = $1`, ids[1])
			},
			wantBreak: 1, wantCount: 2,
		},
		{
			name: "a deleted first remaining event",
			tamper: func(t *testing.T, f *pruneFixture, ids []uuid.UUID) {
				f.tamperEvents(t, `DELETE FROM "AuditEvents" WHERE "Id" = $1`, ids[0])
			},
			wantBreak: 1, wantCount: 1,
		},
		{
			name: "a deleted event in the middle",
			tamper: func(t *testing.T, f *pruneFixture, ids []uuid.UUID) {
				f.tamperEvents(t, `DELETE FROM "AuditEvents" WHERE "Id" = $1`, ids[1])
			},
			wantBreak: 2, wantCount: 2,
		},
		{
			name: "an anchor that points at another hash",
			tamper: func(t *testing.T, f *pruneFixture, ids []uuid.UUID) {
				f.tamperAnchors(t, `UPDATE "AuditAnchors" SET "LastHash" = sha256('forged')`)
			},
			wantBreak: 0, wantCount: 1,
		},
		{
			name: "an anchor that was removed",
			tamper: func(t *testing.T, f *pruneFixture, ids []uuid.UUID) {
				f.tamperAnchors(t, `DELETE FROM "AuditAnchors"`)
			},
			wantBreak: 0, wantCount: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newPruneFixture(t)
			f.seed(t, 3, 3, f.org)
			f.prune(t, 2)
			ids := f.ids(t, f.org)
			require.Len(t, ids, 3)
			require.True(t, f.verify(t).Valid)

			tt.tamper(t, f, ids)
			res := f.verify(t)
			assert.False(t, res.Valid)
			require.NotNil(t, res.FirstBrokenID)
			assert.Equal(t, ids[tt.wantBreak], *res.FirstBrokenID)
			assert.Equal(t, tt.wantCount, res.Checked)
		})
	}
}

func (f *pruneFixture) tamperEvents(t *testing.T, statement string, args ...any) {
	t.Helper()
	f.tamperTable(t, "AuditEvents", "TR_AuditEvents_AppendOnly", statement, args...)
}

func (f *pruneFixture) tamperAnchors(t *testing.T, statement string) {
	t.Helper()
	f.tamperTable(t, "AuditAnchors", "TR_AuditAnchors_Guard", statement)
}

func (f *pruneFixture) tamperTable(t *testing.T, table, trigger, statement string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, fmt.Sprintf(`ALTER TABLE %q DISABLE TRIGGER %q`, table, trigger))
	require.NoError(t, err, "tampering needs the table owner")
	_, err = tx.Exec(ctx, statement, args...)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
}

func (f *pruneFixture) ids(t *testing.T, org uuid.UUID) []uuid.UUID {
	t.Helper()
	return fixture{pool: f.pool, service: f.service, org: f.org}.ids(t, org)
}

func TestConcurrentPrunesAndWritersKeepTheChainValid(t *testing.T) {
	f := newPruneFixture(t)
	f.seed(t, 12, 2, f.org)
	*f.clock = f.base

	var wg sync.WaitGroup
	reports := make([]retention.Report, 3)
	runErrs := make([]error, 3)
	writeErrs := make([]error, 3)
	for i := range reports {
		wg.Add(2)
		go func() {
			defer wg.Done()
			reports[i], runErrs[i] = f.runner(2).Run(context.Background())
		}()
		go func() {
			defer wg.Done()
			writeErrs[i] = f.service.Handle(context.Background(), audited(fmt.Sprintf("test.live%d", i), f.org))
		}()
	}
	wg.Wait()
	for i := range reports {
		require.NoError(t, runErrs[i])
		require.NoError(t, writeErrs[i])
	}
	var deleted int64
	for _, r := range reports {
		deleted += r.Deleted["AuditEvents"]
	}
	f.prune(t, 2)
	assert.EqualValues(t, 12, deleted, "every old event is deleted once, whichever run got the lock")
	assert.True(t, f.verify(t).Valid)
	assert.Equal(t, 5, f.countEvents(context.Background(), t, &f.org), "two recent events and three live ones remain")
}

func audited(action string, orgs ...uuid.UUID) eventbus.Event {
	return eventbus.Event{Name: action, Payload: eventbus.Audited{
		OrganizationIDs: orgs, TargetType: "test", TargetID: action, IP: "203.0.113.7", Data: map[string]string{"Name": action},
	}}
}
