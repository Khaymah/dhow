package e2e_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
)

const (
	tagName        = "v1.0.0"
	tagHeadPath    = "GET /repository/tags/" + tagName
	rotatePath     = "POST /access_tokens/self/rotate"
	lostAction     = "project.repository_token_lost"
	renewalAction  = "project.repository_token_renewal_unsupported"
	secondHook     = "0123456789abcdef0123456789abcdef"
	tagDeliveryFmt = "b7a1c3e2-0000-4000-8000-0000000001"
)

func (c connectedRepo) pushTag(delivery string) apptest.Response {
	return c.send(hookPath(c.repo), gitlabHeaders(c.secret, "Tag Push Hook", tagDeliveryFmt+delivery), gitlabBody("refs/tags/"+tagName, sha))
}

func (c connectedRepo) renew(t *testing.T) sources.TokenRenewal {
	t.Helper()
	pass, err := c.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	return pass
}

func TestAStaleTokenRejectedAfterARotationDoesNotMarkTheFreshTokenLost(t *testing.T) {
	c := newConnected(t)
	c.expire(t, 5*24*time.Hour)
	fired := false
	c.fake.onHead = func() {
		if fired {
			return
		}
		fired = true
		assert.Equal(t, 1, c.renew(t).Renewed)
	}
	res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000101", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Len(t, c.triggers.Received(), 1)
	assert.Zero(t, c.notes(t), "the head was checked with the fresh token")
	assert.Equal(t, "ready", c.state(t))
	assert.NotContains(t, auditData(t, c.world), lostAction)
	heads := c.fake.called(http.MethodGet, "/repository/branches/main")
	require.Len(t, heads, 2)
	assert.Equal(t, "Bearer "+c.fake.projTok, heads[1].Auth)
}

func TestA403IsTransientUnlessTheTokenItselfIsRefused(t *testing.T) {
	t.Run("a transient 403 keeps the repository usable and the webhook retryable", func(t *testing.T) {
		c := newConnected(t)
		c.fake.failWith("GET /repository/branches/main", failure{Status: http.StatusForbidden})
		res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000111", "refs/heads/main", sha)
		requireError(t, res, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
		assert.Equal(t, 0, c.deliveries(t))
		assert.Equal(t, "ready", c.state(t))
		assert.NotContains(t, auditData(t, c.world), lostAction)
		assert.Len(t, c.fake.called(http.MethodGet, "/personal_access_tokens/self"), 1)
	})
	t.Run("a transient 403 on a commit status is retried later", func(t *testing.T) {
		c := newConnected(t)
		c.fake.failWith("POST /statuses/"+sha, failure{Status: http.StatusForbidden})
		recordStatus(t, c, uuid.New(), sources.StatusSuccess)
		pass, err := c.env.Wired.Sources.SendStatuses(context.Background())
		require.NoError(t, err)
		assert.Equal(t, 1, pass.Failed)
		assert.Equal(t, "ready", c.state(t))
		c.fake.clearFailures()
		c.env.Clock.Advance(time.Hour)
		pass, err = c.env.Wired.Sources.SendStatuses(context.Background())
		require.NoError(t, err)
		assert.Equal(t, 1, pass.Sent)
	})
	probes := map[string]func(*fakeGitLab){
		"the self probe is refused":   func(f *fakeGitLab) { f.dead = true },
		"the self probe says revoked": func(f *fakeGitLab) { f.selfGone = true },
	}
	for name, kill := range probes {
		t.Run(name, func(t *testing.T) {
			c := newConnected(t)
			kill(c.fake)
			c.fake.failWith("GET /repository/branches/main", failure{Status: http.StatusForbidden})
			res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000112", "refs/heads/main", sha)
			require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
			assert.Equal(t, 1, c.notes(t))
			assert.Equal(t, "gitlab_token_lost", c.state(t))
			assert.Contains(t, auditData(t, c.world), lostAction)
		})
	}
}

func TestATagHeadCheckHandlesARefusedTokenAndAMissingTag(t *testing.T) {
	for name, status := range map[string]int{"401": http.StatusUnauthorized, "403": http.StatusForbidden} {
		t.Run(name, func(t *testing.T) {
			c := newConnected(t)
			c.fake.setHead("tags", tagName, sha)
			c.fake.selfGone = status == http.StatusForbidden
			c.fake.failWith(tagHeadPath, failure{Status: status})
			res := c.pushTag("01")
			require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
			assert.Len(t, c.triggers.Received(), 1)
			assert.Equal(t, 1, c.notes(t))
			assert.Equal(t, "gitlab_token_lost", c.state(t))
		})
	}
	t.Run("a missing tag and a missing branch are superseded without a run", func(t *testing.T) {
		c := newConnected(t)
		c.fake.setHead("branches", "main", "")
		for _, res := range []apptest.Response{
			c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000121", "refs/heads/main", sha), c.pushTag("02"),
		} {
			require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
		}
		assert.Empty(t, c.triggers.Received())
		superseded := 0
		for outcome, n := range c.outcomes(t) {
			if strings.HasSuffix(outcome, ":superseded") {
				superseded += n
			}
		}
		assert.Equal(t, 2, superseded)
		assert.Equal(t, "ready", c.state(t))
	})
}

func (c connectedRepo) addSecondTokenRow(t *testing.T, expires time.Time) {
	t.Helper()
	other := c.env.SeedProject(c.org, uuid.MustParse(c.owner.UserID))
	_, err := c.env.Pool.Exec(context.Background(), `
		INSERT INTO "Repositories"
		SELECT (jsonb_populate_record(r, jsonb_build_object('Id', uuidv7(), 'ProjectId', $1::uuid, 'HookId', $2::text,
			'FullName', 'group/second', 'ExternalId', '78', 'ApiTokenExpiresAt', $3::timestamptz))).*
		FROM "Repositories" r WHERE r."ProjectId" = $4`, other, secondHook, expires, c.project)
	require.NoError(t, err)
}

func TestARowQueuedBehindARotationInProgressIsNotClaimedOrRotatedByAnotherInstance(t *testing.T) {
	c := newConnected(t)
	c.expire(t, 5*24*time.Hour)
	c.addSecondTokenRow(t, c.env.Clock.Now().Add(6*24*time.Hour))
	fired := false
	c.fake.onRotate = func() {
		if fired {
			return
		}
		fired = true
		assert.Equal(t, 1, c.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "ApiTokenRenewingUntil" IS NOT NULL`),
			"only the row being rotated holds a lease")
		second := c.renew(t)
		assert.Zero(t, second.Renewed)
		assert.Zero(t, c.fake.rotations, "the row the first instance is rotating is not rotated again")
	}
	first := c.renew(t)
	assert.Equal(t, 1, first.Renewed)
	assert.Equal(t, 1, c.fake.rotations)
	assert.False(t, c.fake.dead)
}

func TestAGitLabThatCannotRenewTheTokenIsReportedOnceAndNeverRetried(t *testing.T) {
	for name, status := range map[string]int{"404": http.StatusNotFound, "405": http.StatusMethodNotAllowed} {
		t.Run(name, func(t *testing.T) {
			c := newConnected(t)
			c.expire(t, 5*24*time.Hour)
			c.fake.failWith(rotatePath, failure{Status: status})
			pass := c.renew(t)
			assert.Equal(t, 1, pass.Unsupported)
			assert.Zero(t, pass.Failed)
			assert.Equal(t, "gitlab_token_renewal_unsupported", c.state(t))
			assert.Equal(t, 1, strings.Count(auditData(t, c.world), renewalAction))

			c.env.Clock.Advance(time.Hour)
			pass = c.renew(t)
			assert.Zero(t, pass.Renewed+pass.Failed+pass.Unsupported)
			assert.Len(t, c.fake.called(http.MethodPost, "/access_tokens/self/rotate"), 1)
			assert.Equal(t, 1, strings.Count(auditData(t, c.world), renewalAction))

			res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000131", "refs/heads/main", sha)
			require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
			assert.Zero(t, c.notes(t), "the token still works until it expires")
		})
	}
}

func TestAnAuditFailureAfterTheLinkCommittedDoesNotUndoTheGitLabSetup(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	_, err := g.env.Pool.Exec(context.Background(), `
		CREATE FUNCTION refuse_link_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW."Action" = 'project.repository_linked' THEN RAISE EXCEPTION 'the audit store is down'; END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER refuse_link_audit BEFORE INSERT ON "AuditEvents" FOR EACH ROW EXECUTE FUNCTION refuse_link_audit();`)
	require.NoError(t, err)
	state, code := g.authorize(t)
	res := g.callback(g.owner, state, code)
	assert.GreaterOrEqual(t, res.Status, http.StatusInternalServerError, string(res.Raw))
	assert.Equal(t, 1, g.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE NOT "IsDeleted"`))
	assert.Empty(t, g.fake.called(http.MethodDelete, "/hooks/101"))
	assert.Empty(t, g.fake.called(http.MethodDelete, "/deploy_keys/101"))
	assert.Empty(t, g.fake.called(http.MethodDelete, "/personal_access_tokens/self"))
}

func TestACloneUrlThatIsNotSshIsRefusedBeforeAnythingIsCreated(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	g.fake.httpsURL = true
	state, code := g.authorize(t)
	requireError(t, g.callback(g.owner, state, code), http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	assert.Empty(t, g.fake.called(http.MethodPost, "/deploy_keys"))
	assert.Equal(t, 0, g.env.CountRows(`SELECT count(*) FROM "Repositories"`))
	assert.True(t, g.fake.revoked)
}
