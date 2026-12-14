package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	anchortest "github.com/Khaymah/dhow/apps/server/internal/Core/AuditAnchor/Testing"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	retention "github.com/Khaymah/dhow/apps/server/internal/Database/Retention"
	dbtest "github.com/Khaymah/dhow/apps/server/internal/Database/Testing"
	audit "github.com/Khaymah/dhow/apps/server/internal/Modules/Audit"
)

func TestAuditFactsFollowTheEventsAndTheFirstPurge(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.NewPool(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reports := auditReports{db: pool, days: 90, log: log}

	facts, known := reports.AuditFacts(ctx)
	require.True(t, known)
	assert.Equal(t, installer.AuditFacts{Days: 90}, facts, "an empty instance has nothing to lose")

	now := time.Now().UTC()
	clock := now.Add(-100 * 24 * time.Hour)
	anchors := anchortest.New(t, 1)
	svc := audit.NewService(pool, log, func() time.Time { return clock }).WithAnchorKeys(anchors)
	ev := eventbus.Event{Name: "test.old", Payload: eventbus.Audited{TargetType: "test", TargetID: "old", IP: "203.0.113.7", Data: map[string]string{"Name": "old"}}}
	require.NoError(t, svc.Handle(ctx, ev))

	facts, known = reports.AuditFacts(ctx)
	require.True(t, known)
	assert.Equal(t, installer.AuditFacts{Days: 90, Expired: true}, facts, "old events wait for the first purge")

	runner := retention.New(retention.Options{Pool: pool, Log: log, Now: func() time.Time { return now }, AuditDays: 90, Anchors: anchors})
	_, err := runner.Run(ctx)
	require.NoError(t, err)

	facts, known = reports.AuditFacts(ctx)
	require.True(t, known)
	assert.Equal(t, installer.AuditFacts{Days: 90, Pruned: true}, facts)

	assert.Equal(t, installer.AuditFacts{}, func() installer.AuditFacts {
		pool.Close()
		f, ok := reports.AuditFacts(ctx)
		assert.False(t, ok, "a database that cannot be read gives no verdict")
		return f
	}())
}
