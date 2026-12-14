package e2e_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

func (d deployWorld) recoverOnce(t *testing.T) (int, int) {
	t.Helper()
	res, err := d.env.Wired.Options.Envs.Recover(context.Background())
	require.NoError(t, err)
	return res.Probed, res.Retried
}

func (d deployWorld) recoverTogether(t *testing.T, replicas int) (int, int) {
	t.Helper()
	var wg sync.WaitGroup
	var mu sync.Mutex
	probed, retried := 0, 0
	for range replicas {
		wg.Go(func() {
			res, err := d.env.Wired.Options.Envs.Recover(context.Background())
			assert.NoError(t, err)
			mu.Lock()
			probed, retried = probed+res.Probed, retried+res.Retried
			mu.Unlock()
		})
	}
	wg.Wait()
	return probed, retried
}

func (d deployWorld) automaticRuns(t *testing.T, trigger string) int {
	t.Helper()
	return d.env.CountRows(`SELECT count(*) FROM "PipelineRuns" WHERE "Trigger" = $1 AND "TriggeredByUserId" IS NULL`, trigger)
}

func (d deployWorld) probing(t *testing.T) checkJob {
	t.Helper()
	d.env.StartRuns()
	g, err := d.runner.Lease(context.Background(), 1, 0)
	require.NoError(t, err)
	require.NotNil(t, g, "the automatic check queued a job")
	require.Equal(t, "check", d.env.RunJobKey(uuid.MustParse(g.Grant.GetJobId())))
	_, err = d.runner.Start(g)
	require.NoError(t, err)
	require.NoError(t, d.runner.BeginStep(g.Ref, 0, true))
	var run uuid.UUID
	require.NoError(t, d.env.Pool.QueryRow(context.Background(),
		`SELECT "Id" FROM "PipelineRuns" WHERE "Trigger" = 'check' ORDER BY "CreatedAt" DESC, "Id" DESC LIMIT 1`).Scan(&run))
	return checkJob{deployWorld: d, run: run, grant: g}
}

func (c checkJob) finish(t *testing.T) {
	t.Helper()
	require.NoError(t, c.runner.EndStep(c.grant.Ref, 0, 19))
	require.NoError(t, c.runner.Complete(c.grant, failed, 19, runnerv1.FailureReason_FAILURE_REASON_TARGET_CHECK_FAILED))
}

func (d deployWorld) interrupted(t *testing.T) (string, []uuid.UUID) {
	t.Helper()
	release, h := checkJob{deployWorld: d}.unknownRelease(t)
	d.sql(t, `UPDATE "DeploymentReleases" SET "CreatedAt" = "CreatedAt" - interval '1 day' WHERE "ReleaseId" <> $1`, release)
	return release, h
}

func (d deployWorld) ageReleases(t *testing.T, by time.Duration) {
	t.Helper()
	d.sql(t, `UPDATE "DeploymentReleases" SET "FinishedAt" = "FinishedAt" - $1::interval, "ProbedAt" = "ProbedAt" - $1::interval`, by.String())
}

func (d deployWorld) lockExpires(t *testing.T) {
	t.Helper()
	d.ageReleases(t, config.ProbeLockExpiry+time.Second)
}

func (d deployWorld) probeAttempts(t *testing.T, release string) int {
	t.Helper()
	return d.env.CountRows(`SELECT "ProbeAttempts" FROM "DeploymentReleases" WHERE "ReleaseId" = $1`, release)
}

func TestAnInterruptedReleaseIsNotProbedWhileItsRemoteLockCanStillBeHeld(t *testing.T) {
	d := newDeployWorld(t)
	release, _ := d.interrupted(t)

	probed, retried := d.recoverOnce(t)
	assert.Zero(t, probed+retried)
	d.ageReleases(t, config.ProbeLockExpiry-time.Minute)
	probed, _ = d.recoverOnce(t)
	assert.Zero(t, probed, "the lock of the dead runner may still be valid on the server")
	assert.Zero(t, d.checkRuns(t))
	assert.Equal(t, "unknown", groupStateOf(t, d, release))
}

func TestAnInterruptedReleaseIsProbedOnceTheLockExpiredAndTheRealStateIsWritten(t *testing.T) {
	d := newDeployWorld(t)
	release, h := d.interrupted(t)
	d.lockExpires(t)

	probed, _ := d.recoverOnce(t)
	require.Equal(t, 1, probed)
	assert.Equal(t, 1, d.automaticRuns(t, "check"), "the run has no user: nobody asked for it")
	assert.Equal(t, "unknown", groupStateOf(t, d, release), "starting the probe assumes nothing")
	assert.Equal(t, 1, d.env.AuditCount("deployment.target_check_requested"))

	c := d.probing(t)
	assert.Equal(t, "check", c.view(t, c.run).Run.Trigger)
	c.report(t,
		checked(h[0], "ok", "11-aaaaaaaa-0", "11-aaaaaaaa-0", 5<<30),
		checked(h[1], "ok", "11-aaaaaaaa-0", "11-aaaaaaaa-0", 5<<30),
	)
	assert.Equal(t, "rolled_back", groupStateOf(t, d, release), "the state came from the servers")
	assert.Equal(t, 1, d.env.AuditCount("deployment.release_repaired"))
	assert.Equal(t, 1, d.env.AuditCount("deployment.target_checked")-1, "the usual events of a check were emitted")

	d.ageReleases(t, config.ProbeRetryAfter+time.Second)
	probed, _ = d.recoverOnce(t)
	assert.Zero(t, probed, "a repaired release is never probed again")
	assert.Equal(t, 1, d.automaticRuns(t, "check"))
}

func TestReplicasProbeAnInterruptedReleaseOnlyOnce(t *testing.T) {
	d := newDeployWorld(t)
	release, _ := d.interrupted(t)
	d.lockExpires(t)

	probed, _ := d.recoverTogether(t, 8)
	assert.Equal(t, 1, probed)
	assert.Equal(t, 1, d.automaticRuns(t, "check"))
	assert.Equal(t, 1, d.probeAttempts(t, release))
}

func TestAProbeThatCannotReachTheServersIsRetriedUntilTheLimitThenLeftToAPerson(t *testing.T) {
	d := newDeployWorld(t)
	release, h := d.interrupted(t)
	d.lockExpires(t)
	for attempt := 1; attempt <= config.ProbeMaxAttempts; attempt++ {
		probed, _ := d.recoverOnce(t)
		require.Equal(t, 1, probed, "attempt %d", attempt)
		assert.Equal(t, attempt, d.probeAttempts(t, release))
		c := d.probing(t)
		c.report(t, checked(h[0], "unreachable", "", "", 0))
		c.finish(t)
		probed, _ = d.recoverOnce(t)
		assert.Zero(t, probed, "no retry before the backoff")
		d.ageReleases(t, config.ProbeRetryAfter+time.Second)
	}
	probed, _ := d.recoverOnce(t)
	assert.Zero(t, probed, "the limit was reached")
	assert.Equal(t, config.ProbeMaxAttempts, d.automaticRuns(t, "check"))
	assert.Equal(t, "unknown", groupStateOf(t, d, release), "the release is never assumed fine")
}

func TestAProbeThatReadAnAnswerIsNotRepeatedEvenWhenNothingWasRepaired(t *testing.T) {
	d := newDeployWorld(t)
	release, h := d.interrupted(t)
	d.lockExpires(t)
	require.Equal(t, 1, firstOf(d.recoverOnce(t)))
	c := d.probing(t)
	c.report(t, checked(h[0], "diverged", release, "11-aaaaaaaa-0", 5<<30))
	c.finish(t)

	d.ageReleases(t, config.ProbeRetryAfter+time.Second)
	assert.Zero(t, firstOf(d.recoverOnce(t)))
	assert.Equal(t, 1, d.automaticRuns(t, "check"))
	assert.Equal(t, "unknown", groupStateOf(t, d, release))
}

func TestAProbeThatNeverRanIsRetriedAfterTheBackoff(t *testing.T) {
	d := newDeployWorld(t)
	release, _ := d.interrupted(t)
	d.lockExpires(t)
	require.Equal(t, 1, firstOf(d.recoverOnce(t)))
	d.ageReleases(t, config.ProbeRetryAfter/2)
	assert.Zero(t, firstOf(d.recoverOnce(t)))
	d.ageReleases(t, config.ProbeRetryAfter)
	assert.Equal(t, 1, firstOf(d.recoverOnce(t)))
	assert.Equal(t, 2, d.probeAttempts(t, release))
}

func TestAnUnknownReleaseWithANewerReleaseOrAPausedEnvironmentIsNotProbed(t *testing.T) {
	d := newDeployWorld(t)
	release, _ := d.interrupted(t)
	d.lockExpires(t)
	d.sql(t, `UPDATE "Environments" SET "PausedAt" = now(), "PausedByUserId" = $1, "PausedReason" = 'x' WHERE "Id" = $2`, d.ownerID, d.prod)
	assert.Zero(t, firstOf(d.recoverOnce(t)), "a paused environment is left alone")
	d.sql(t, `UPDATE "Environments" SET "PausedAt" = NULL, "PausedByUserId" = NULL, "PausedReason" = NULL WHERE "Id" = $1`, d.prod)
	d.sql(t, `INSERT INTO "DeploymentReleases"
		("OrganizationId", "DeploymentId", "RunJobId", "JobId", "LeaseId", "TargetId", "StepIndex", "ReleaseId", "State", "FinishedAt")
		SELECT r."OrganizationId", r."DeploymentId", r."RunJobId", r."JobId", gen_random_uuid(), r."TargetId", 9, '90-newer-0', 'succeeded', now()
		FROM "DeploymentReleases" r WHERE r."ReleaseId" = $1`, release)
	assert.Zero(t, firstOf(d.recoverOnce(t)), "a newer release means the next deploy already found the state")
	assert.Zero(t, d.checkRuns(t))
}

func firstOf(a, _ int) int { return a }
