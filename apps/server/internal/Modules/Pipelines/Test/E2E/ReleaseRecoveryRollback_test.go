package e2e_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

func (r rollbackJob) failOnTheSecondServer(t *testing.T) {
	t.Helper()
	h := r.hosts()
	failedHost := ev(kindRbFailed, h[1])
	failedHost.Reason = "health_check_failed"
	r.report(t, &runnerv1.DeployEvent{Kind: kindStarted, ReleaseId: r.release(), PreviousReleaseId: r.current, Mode: "rollback"},
		ev(kindUploaded, h[0]), ev(kindSwitched, h[0]), ev(kindUploaded, h[1]), ev(kindSwitched, h[1]), failedHost,
		ev(kindUploaded, h[2]), ev(kindSkipped, h[2]))
	group := ev(kindRbFailed, uuid.Nil)
	group.Reason = "health_check_failed"
	r.report(t, group)
	require.NoError(t, r.rollRunner.EndStep(r.grant.Ref, 0, 12))
	require.NoError(t, r.rollRunner.Complete(r.grant, failed, 12, runnerv1.FailureReason_FAILURE_REASON_DEPLOY_ROLLBACK_FAILED))
}

func (s shipped) failedManualRollback(t *testing.T) rollbackJob {
	t.Helper()
	s.sql(t, `UPDATE "DeploymentReleases" SET "CreatedAt" = "CreatedAt" - interval '1 day' WHERE "ReleaseId" = $1`, earlier)
	r := s.rollingBack(t, earlier)
	r.failOnTheSecondServer(t)
	return r
}

func (s shipped) automaticRetry(t *testing.T) rollbackJob {
	t.Helper()
	s.env.StartRuns()
	g, err := s.rollRunner.Lease(context.Background(), 1, 0)
	require.NoError(t, err)
	require.NotNil(t, g, "the automatic retry queued a rollback job")
	require.Equal(t, "rollback", s.env.RunJobKey(uuid.MustParse(g.Grant.GetJobId())))
	_, err = s.rollRunner.Start(g)
	require.NoError(t, err)
	require.NoError(t, s.rollRunner.BeginStep(g.Ref, 0, true))
	var run uuid.UUID
	require.NoError(t, s.env.Pool.QueryRow(context.Background(),
		`SELECT "Id" FROM "PipelineRuns" WHERE "Trigger" = 'rollback' AND "TriggeredByUserId" IS NULL`).Scan(&run))
	return rollbackJob{shipped: s, run: run, grant: g}
}

func (s shipped) rollbackRuns(t *testing.T) int {
	t.Helper()
	return s.env.CountRows(`SELECT count(*) FROM "PipelineRuns" WHERE "Trigger" = 'rollback'`)
}

func TestAFailedManualRollbackIsRetriedOnceAfterTheBackoffAndTheRetryCanSucceed(t *testing.T) {
	s := newDeployWorld(t).shipped(t)
	first := s.failedManualRollback(t)
	require.Equal(t, 1, s.env.AuditCount("deployment.release_rollback_failed"))

	_, retried := s.recoverOnce(t)
	assert.Zero(t, retried, "the retry waits for the backoff")
	s.ageReleases(t, config.RollbackRetryAfter+time.Second)
	_, retried = s.recoverOnce(t)
	require.Equal(t, 1, retried)
	assert.Equal(t, 2, s.rollbackRuns(t))
	assert.Equal(t, 1, s.automaticRuns(t, "rollback"), "the retry is a run nobody asked for")
	assert.Equal(t, 2, s.env.AuditCount("deployment.rollback_requested"), "the manual request and the automatic retry are both recorded")
	assert.Equal(t, 1, s.env.CountRows(`SELECT count(*) FROM "DeploymentReleases" WHERE "RollbackRetriedAt" IS NOT NULL AND "ReleaseId" = $1`, first.release()))

	retry := s.automaticRetry(t)
	require.NotEqual(t, first.release(), retry.release())
	assert.Equal(t, earlier, retry.grant.Grant.GetSpec().GetSteps()[0].GetPlugin().GetInputs()["release"])
	assert.Equal(t, "https://{host}/healthz", retry.grant.Grant.GetSpec().GetSteps()[0].GetPlugin().GetInputs()["health_check_url"])
	retry.switchAll(t)
	retry.report(t, ev(kindVerified, uuid.Nil))
	kind, state, restored := retry.rows(t)
	assert.Equal(t, "rollback", kind)
	assert.Equal(t, "succeeded", state)
	assert.Equal(t, earlier, restored)

	_, retried = s.recoverOnce(t)
	assert.Zero(t, retried)
	assert.Equal(t, 2, s.rollbackRuns(t), "exactly one retry")
}

func TestARetryThatAlsoFailsLeavesTheGroupRollbackFailedForAPersonAndNeverLoops(t *testing.T) {
	s := newDeployWorld(t).shipped(t)
	first := s.failedManualRollback(t)
	s.ageReleases(t, config.RollbackRetryAfter+time.Second)
	require.Equal(t, 1, secondOf(s.recoverOnce(t)))

	retry := s.automaticRetry(t)
	retry.failOnTheSecondServer(t)
	_, state, _ := retry.rows(t)
	assert.Equal(t, "rollback_failed", state)
	_, state, _ = first.rows(t)
	assert.Equal(t, "rollback_failed", state)
	assert.Equal(t, 2, s.env.AuditCount("deployment.release_rollback_failed"), "each failure raised its own high severity event")

	for range 3 {
		s.ageReleases(t, config.RollbackRetryAfter+time.Second)
		assert.Zero(t, secondOf(s.recoverOnce(t)), "a failed retry needs a person")
	}
	assert.Equal(t, 2, s.rollbackRuns(t))
	assert.Equal(t, 1, s.automaticRuns(t, "rollback"))
}

func TestARollbackRetryIsNeverStartedTwiceByReplicasOrAfterARestartBetweenTheAttempts(t *testing.T) {
	s := newDeployWorld(t).shipped(t)
	s.failedManualRollback(t)
	s.ageReleases(t, config.RollbackRetryAfter+time.Second)

	_, retried := s.recoverTogether(t, 8)
	assert.Equal(t, 1, retried)
	assert.Equal(t, 1, s.automaticRuns(t, "rollback"))
	_, retried = s.recoverOnce(t)
	assert.Zero(t, retried, "the claim lives in the database, so a restart does not start another")
}

func TestAClaimedRetryThatDiedBeforeItsRunStartedIsNotRepeated(t *testing.T) {
	s := newDeployWorld(t).shipped(t)
	s.failedManualRollback(t)
	s.ageReleases(t, config.RollbackRetryAfter+time.Second)
	s.sql(t, `UPDATE "DeploymentReleases" SET "RollbackRetriedAt" = now() WHERE "Kind" = 'rollback'`)

	_, retried := s.recoverOnce(t)
	assert.Zero(t, retried, "at most one retry: the rest is for a person")
	assert.Equal(t, 1, s.rollbackRuns(t))
}

func TestARetryIsLeftToAPersonWhenTheFailureIsOldWhenSomethingNewerRanOrTheEnvironmentIsPaused(t *testing.T) {
	t.Run("the control plane was down for longer than the window", func(t *testing.T) {
		s := newDeployWorld(t).shipped(t)
		s.failedManualRollback(t)
		s.ageReleases(t, config.RollbackRetryWindow+time.Minute)
		assert.Zero(t, secondOf(s.recoverOnce(t)))
		assert.Equal(t, 1, s.rollbackRuns(t))
	})
	t.Run("a newer release already started on the target", func(t *testing.T) {
		s := newDeployWorld(t).shipped(t)
		first := s.failedManualRollback(t)
		s.ageReleases(t, config.RollbackRetryAfter+time.Second)
		s.sql(t, `INSERT INTO "DeploymentReleases"
			("OrganizationId", "DeploymentId", "RunJobId", "JobId", "LeaseId", "TargetId", "StepIndex", "ReleaseId", "State", "FinishedAt")
			SELECT r."OrganizationId", r."DeploymentId", r."RunJobId", r."JobId", gen_random_uuid(), r."TargetId", 8, '91-newer-0', 'succeeded', now()
			FROM "DeploymentReleases" r WHERE r."ReleaseId" = $1`, first.release())
		assert.Zero(t, secondOf(s.recoverOnce(t)))
		assert.Equal(t, 1, s.rollbackRuns(t))
	})
	t.Run("the environment is paused", func(t *testing.T) {
		s := newDeployWorld(t).shipped(t)
		s.failedManualRollback(t)
		s.ageReleases(t, config.RollbackRetryAfter+time.Second)
		s.sql(t, `UPDATE "Environments" SET "PausedAt" = now(), "PausedByUserId" = $1, "PausedReason" = 'x' WHERE "Id" = $2`, s.ownerID, s.prod)
		assert.Zero(t, secondOf(s.recoverOnce(t)))
		assert.Equal(t, 1, s.rollbackRuns(t))
	})
	t.Run("the release to restore is no longer a successful deploy", func(t *testing.T) {
		s := newDeployWorld(t).shipped(t)
		s.failedManualRollback(t)
		s.ageReleases(t, config.RollbackRetryAfter+time.Second)
		s.sql(t, `UPDATE "DeploymentReleases" SET "State" = 'unknown', "FinishedAt" = "FinishedAt" WHERE "ReleaseId" = $1`, earlier)
		assert.Zero(t, secondOf(s.recoverOnce(t)))
		assert.Equal(t, 1, s.rollbackRuns(t))
	})
}

func secondOf(_, b int) int { return b }
