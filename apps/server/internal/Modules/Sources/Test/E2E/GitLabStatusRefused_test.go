package e2e_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
)

const (
	statusRefusedAction = "project.repository_status_refused"
	statusRefusedState  = "gitlab_status_refused"
)

func (c connectedRepo) refusedEvents() int {
	return c.env.CountRows(`SELECT count(*) FROM "AuditEvents" WHERE "Action" = '` + statusRefusedAction + `'`)
}

func (c connectedRepo) sendStatuses(t *testing.T) sources.StatusPass {
	t.Helper()
	pass, err := c.env.Wired.Sources.SendStatuses(context.Background())
	require.NoError(t, err)
	return pass
}

func TestAStatusGitLabRefusesOnAProtectedBranchIsNotRetriedAndIsShownToTheUser(t *testing.T) {
	c := newConnected(t)
	c.fake.failWith("POST /statuses/"+sha, failure{Status: http.StatusForbidden})
	recordStatus(t, c, uuid.New(), sources.StatusSuccess)

	pass := c.sendStatuses(t)
	assert.Equal(t, sources.StatusPass{Refused: 1}, pass)
	assert.Equal(t, statusRefusedState, c.state(t))
	assert.Equal(t, 1, c.refusedEvents())
	assert.Equal(t, 1, c.env.CountRows(`SELECT count(*) FROM "CommitStatusReports" WHERE "AbandonedAt" IS NOT NULL AND "SentState" IS NULL`))
	assert.Len(t, c.fake.called(http.MethodPost, "/statuses/"+sha), 1)

	c.env.Clock.Advance(time.Hour)
	assert.Equal(t, sources.StatusPass{}, c.sendStatuses(t), "a refused report is not claimed again")
	assert.Len(t, c.fake.called(http.MethodPost, "/statuses/"+sha), 1)

	recordStatus(t, c, uuid.New(), sources.StatusFailed)
	assert.Equal(t, sources.StatusPass{Refused: 1}, c.sendStatuses(t))
	assert.Equal(t, 1, c.refusedEvents(), "the event is recorded once while the state holds")
	assert.Equal(t, statusRefusedState, c.state(t))
}

func TestTheRefusedStateClearsWhenGitLabAcceptsAStatusAgain(t *testing.T) {
	c := newConnected(t)
	c.fake.failWith("POST /statuses/"+sha, failure{Status: http.StatusForbidden})
	recordStatus(t, c, uuid.New(), sources.StatusSuccess)
	require.Equal(t, 1, c.sendStatuses(t).Refused)
	require.Equal(t, statusRefusedState, c.state(t))

	c.fake.clearFailures()
	recordStatus(t, c, uuid.New(), sources.StatusSuccess)
	assert.Equal(t, sources.StatusPass{Sent: 1}, c.sendStatuses(t))
	assert.Equal(t, "ready", c.state(t))
	assert.Equal(t, 1, c.refusedEvents())
}

func TestARefused403WithADeadTokenMarksTheTokenLostNotTheStatusRefused(t *testing.T) {
	c := newConnected(t)
	c.fake.selfGone = true
	c.fake.failWith("POST /statuses/"+sha, failure{Status: http.StatusForbidden})
	recordStatus(t, c, uuid.New(), sources.StatusSuccess)
	assert.Equal(t, sources.StatusPass{Unneeded: 1}, c.sendStatuses(t))
	assert.Equal(t, "gitlab_token_lost", c.state(t))
	assert.Zero(t, c.refusedEvents())
}

func TestAStatus403IsRetriedWhenGitLabCannotSayTheTokenIsAlive(t *testing.T) {
	probes := []struct {
		name    string
		failure failure
	}{
		{"the probe answers 500", failure{Status: http.StatusInternalServerError}},
		{"the probe is rate limited", failure{Status: http.StatusTooManyRequests}},
		{"the probe connection drops", failure{Drop: true}},
	}
	for _, p := range probes {
		t.Run(p.name, func(t *testing.T) {
			c := newConnected(t)
			c.fake.failWith("POST /statuses/"+sha, failure{Status: http.StatusForbidden})
			c.fake.failWith("GET /personal_access_tokens/self", p.failure)
			recordStatus(t, c, uuid.New(), sources.StatusSuccess)
			assert.Equal(t, sources.StatusPass{Failed: 1}, c.sendStatuses(t))
			assert.Equal(t, "ready", c.state(t))
			assert.Zero(t, c.refusedEvents())
		})
	}
}
