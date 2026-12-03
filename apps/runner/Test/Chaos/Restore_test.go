//go:build chaos

package chaos_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	restoreWarmTicks     = 4
	restoreMutatingTicks = 240
	restorePlainTicks    = 20
	restoreAfterTicks    = 3
	restoreFenceWait     = 2 * time.Minute
)

func TestLosingTheDatabaseAndRestoringABackupLosesTheJobsInFlightAndFencesTheOldLeases(t *testing.T) {
	ensureUp(t)
	s := shared.stack
	kit, err := s.newBackupKit()
	require.NoError(t, err)
	mutating, plain, after := uniqueName("restore-mutating"), uniqueName("restore-plain"), uniqueName("restore-after")
	mutatingID := newJob(t, mutating, jobStep{Name: "deploy", Mutating: true, Run: tickScript(mutating, restoreMutatingTicks)})
	plainID := newJob(t, plain, jobStep{Name: "ticks", Run: tickScript(plain, restorePlainTicks)})
	waitTicks(t, mutatingID, mutating, restoreWarmTicks, 3*time.Minute)
	waitTicks(t, plainID, plain, restoreWarmTicks, 3*time.Minute)

	file, err := s.backupCreate(kit)
	require.NoError(t, err)
	require.Equal(t, "succeeded", shared.api.waitJob(t, plainID, 2*time.Minute, finished).Job.State)
	afterID := newJob(t, after, jobStep{Name: "after", Run: tickScript(after, restoreAfterTicks)})
	require.Equal(t, "succeeded", shared.api.waitJob(t, afterID, 3*time.Minute, finished).Job.State)
	highWater := tokenOf(t, after)

	s.killServer()
	require.NoError(t, recreateDatabase(s.dbURL, chaosDatabase))
	waitNoSandboxes(t, restoreFenceWait)
	ticksBefore := len(shared.sink.of(mutating))
	out, err := s.backupRestore(kit, file)
	require.NoError(t, err, out)
	assert.Contains(t, out, "Fencing counter moved to")
	assert.Greater(t, fencingSequence(t), highWater, "the sequence is above every token a runner has seen")
	_, err = s.startServer()
	require.NoError(t, err)

	assertRestoredJobs(t, mutating, plain, mutatingID, plainID, highWater, ticksBefore)
}

func assertRestoredJobs(t *testing.T, mutating, plain, mutatingID, plainID string, highWater int64, ticksBefore int) {
	t.Helper()
	m := shared.api.waitJob(t, mutatingID, 4*time.Minute, finished)
	assert.Equal(t, "lost", m.Job.State)
	assert.Equal(t, "LOST_AFTER_MUTATION", m.Job.FailureReason)
	assert.Equal(t, 1, m.Job.AttemptCount, "a job that may have changed something is not run again")
	assert.Len(t, shared.sink.attempts(mutating), 1)
	assert.Equal(t, ticksBefore, len(shared.sink.of(mutating)), "the old lease is refused, so the old attempt never reports again")

	p := shared.api.waitJob(t, plainID, 5*time.Minute, finished)
	assert.Equal(t, "succeeded", p.Job.State, "the runner accepts a grant that comes after the restore")
	assert.Equal(t, 2, p.Job.AttemptCount)
	assert.Len(t, shared.sink.attempts(plain), 2)
	assert.Empty(t, shared.sink.overlaps(plain))
	assert.Greater(t, tokenOf(t, plain), highWater, "the new attempt carries a token above every token issued before the restore")
	waitNoSandboxes(t, 30*time.Second)
}
