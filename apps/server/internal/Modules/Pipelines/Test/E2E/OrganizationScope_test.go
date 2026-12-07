package e2e_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	triggers "github.com/Khaymah/dhow/apps/server/internal/Core/Triggers"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

func TestRunUpdatesDoNothingForAnotherOrganization(t *testing.T) {
	w := newWorld(t)
	w.production(t)
	w.defs.Put(shaA, pipeline(envPipeline))
	got := w.env.Deliver(w.trigger(triggers.EventPush, "refs/heads/main", shaA))
	require.True(t, got.Created)
	ctx := context.Background()
	other := uuid.New()
	q := sqlc.New(w.env.Pool)
	state := func() string {
		var s string
		require.NoError(t, w.env.Pool.QueryRow(ctx, `SELECT "State" FROM "PipelineRuns" WHERE "Id" = $1`, got.RunID).Scan(&s))
		return s
	}
	jobState := func() string {
		var s string
		require.NoError(t, w.env.Pool.QueryRow(ctx, `SELECT "State" FROM "RunJobs" WHERE "RunId" = $1 AND "Key" = 'build'`, got.RunID).Scan(&s))
		return s
	}
	awaiting := w.env.SeedRun(w.project, "awaiting_approval")
	awaitingState := func() string {
		var s string
		require.NoError(t, w.env.Pool.QueryRow(ctx, `SELECT "State" FROM "PipelineRuns" WHERE "Id" = $1`, awaiting).Scan(&s))
		return s
	}
	require.NoError(t, q.ApproveRun(ctx, sqlc.ApproveRunParams{OrganizationID: other, ID: awaiting, UserID: &w.ownerID}))
	assert.Equal(t, "awaiting_approval", awaitingState())
	require.NoError(t, q.ApproveRun(ctx, sqlc.ApproveRunParams{OrganizationID: w.org, ID: awaiting, UserID: &w.ownerID}))
	assert.Equal(t, "pending", awaitingState())
	w.env.StartRuns()
	var jobID uuid.UUID
	require.NoError(t, w.env.Pool.QueryRow(ctx, `SELECT "Id" FROM "RunJobs" WHERE "RunId" = $1 AND "Key" = 'build'`, got.RunID).Scan(&jobID))

	w.exec(t, `UPDATE "PipelineRuns" SET "State" = 'failed', "FinishedAt" = now() WHERE "Id" = $1`, got.RunID)
	w.exec(t, `UPDATE "RunJobs" SET "State" = 'failed', "FinishedAt" = now() WHERE "Id" = $1`, jobID)
	require.NoError(t, q.ReopenRun(ctx, sqlc.ReopenRunParams{OrganizationID: other, ID: got.RunID}))
	require.NoError(t, q.ResetRunJob(ctx, sqlc.ResetRunJobParams{OrganizationID: other, ID: jobID}))
	assert.Equal(t, "failed", state())
	assert.Equal(t, "failed", jobState())
	require.NoError(t, q.ResetRunJob(ctx, sqlc.ResetRunJobParams{OrganizationID: w.org, ID: jobID}))
	assert.Equal(t, "waiting", jobState())
}
