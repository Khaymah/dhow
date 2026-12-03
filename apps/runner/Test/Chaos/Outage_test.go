//go:build chaos

package chaos_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	outageDuration   = 120 * time.Second
	outageTicks      = 90
	outageGrace      = 5 * time.Second
	outageSampleStep = time.Second
	readyWait        = 2 * time.Minute
)

type healthSamples struct {
	liveFailed  int
	readyOK     int
	ready503    int
	readyOthers int
}

func sampleHealth(s *stack, within, grace time.Duration) healthSamples {
	var h healthSamples
	start := time.Now()
	for time.Since(start) < within {
		if statusOf(s.publicURL+"/api/v1/health/live") != http.StatusOK {
			h.liveFailed++
		}
		ready := statusOf(s.publicURL + "/api/v1/health/ready")
		if time.Since(start) >= grace {
			switch ready {
			case http.StatusOK:
				h.readyOK++
			case http.StatusServiceUnavailable:
				h.ready503++
			default:
				h.readyOthers++
			}
		}
		time.Sleep(outageSampleStep)
	}
	return h
}

func currentServer(s *stack) *process {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.server
}

func TestAPostgresOutageOf120SecondsFailsReadinessAndRecoversWithoutARestart(t *testing.T) {
	ensureUp(t)
	s := shared.stack
	plain, mutating := uniqueName("outage-plain"), uniqueName("outage-mutating")
	plainID := newJob(t, plain, jobStep{Name: "ticks", Run: tickScript(plain, outageTicks)})
	mutatingID := newJob(t, mutating, jobStep{Name: "deploy", Mutating: true, Run: tickScript(mutating, outageTicks)})
	waitTicks(t, plainID, plain, 2, 3*time.Minute)
	waitTicks(t, mutatingID, mutating, 2, 3*time.Minute)
	server := currentServer(s)
	require.NotNil(t, server)
	t.Cleanup(func() { _ = startStoppedPostgres(s.dbURL) })

	require.NoError(t, stopPostgres())
	samples := sampleHealth(s, outageDuration, outageGrace)
	require.NoError(t, startStoppedPostgres(s.dbURL))

	assert.Zero(t, samples.liveFailed, "the process stays alive while the database is away")
	assert.Zero(t, samples.readyOK, "readiness never says ready without the database")
	assert.Positive(t, samples.ready503, "readiness answers 503 while the database is away")
	require.NoError(t, waitReady(s.publicURL+"/api/v1/health/ready", readyWait, server.done), "readiness comes back by itself")
	assert.Same(t, server, currentServer(s), "the server process was not restarted")
	select {
	case <-server.done:
		t.Fatal("the server process exited during the outage")
	default:
	}

	d := shared.api.waitJob(t, plainID, 6*time.Minute, finished)
	assert.Equal(t, "succeeded", d.Job.State)
	assert.Equal(t, 2, d.Job.AttemptCount, "the runner fenced itself, so the job ran again once")
	assert.Empty(t, shared.sink.overlaps(plain), "the two attempts never ran at the same time")
	m := shared.api.waitJob(t, mutatingID, 6*time.Minute, finished)
	assert.Equal(t, "lost", m.Job.State)
	assert.Equal(t, "LOST_AFTER_MUTATION", m.Job.FailureReason)
	assert.Equal(t, 1, m.Job.AttemptCount, "a job that may have changed something never runs again")
	assert.Len(t, shared.sink.attempts(mutating), 1)
	waitNoSandboxes(t, 30*time.Second)
}
