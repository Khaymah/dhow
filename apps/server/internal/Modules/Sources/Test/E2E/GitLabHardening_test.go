package e2e_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

func (c connectedRepo) expire(t *testing.T, in time.Duration) {
	t.Helper()
	_, err := c.env.Pool.Exec(context.Background(), `UPDATE "Repositories" SET "ApiTokenExpiresAt" = $1`, c.env.Clock.Now().Add(in))
	require.NoError(t, err)
}

func (c connectedRepo) state(t *testing.T) string {
	t.Helper()
	return repo(t, c.owner.Get(c.path(""))).State
}

func (c connectedRepo) notes(t *testing.T) int {
	t.Helper()
	return c.env.CountRows(`SELECT count(*) FROM "WebhookDeliveries" WHERE "Note" = 'head_check_skipped'`)
}

func TestTwoConcurrentRenewalsRotateTheTokenOnceAndKeepTheFamilyAlive(t *testing.T) {
	c := newConnected(t)
	c.expire(t, 5*24*time.Hour)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.env.Wired.Sources.RenewGitLabTokens(context.Background())
			assert.NoError(t, err)
		}()
	}
	wg.Wait()
	assert.Equal(t, 1, c.fake.rotations)
	assert.False(t, c.fake.dead, "a second rotation of the spent token would have revoked the family")
	assert.Equal(t, "ready", c.state(t))
	res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000081", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Len(t, c.triggers.Received(), 1)
	assert.Zero(t, c.notes(t))
}

func TestARefusedRotationMarksTheTokenLostAuditsItAndStopsRetrying(t *testing.T) {
	c := newConnected(t)
	c.expire(t, 5*24*time.Hour)
	c.fake.failWith("POST /access_tokens/self/rotate", failure{Status: http.StatusUnauthorized})
	pass, err := c.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Failed)
	got := repo(t, c.owner.Get(c.path("")))
	assert.Equal(t, "gitlab_token_lost", got.State)
	assert.Contains(t, auditData(t, c.world), "project.repository_token_lost")

	c.fake.clearFailures()
	c.env.Clock.Advance(time.Hour)
	pass, err = c.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, pass.Renewed+pass.Failed)
	assert.Zero(t, c.fake.rotations)
}

func TestAFailureBetweenTheRotationAndTheStoreEndsInTheVisibleState(t *testing.T) {
	c := newConnected(t)
	c.expire(t, 5*24*time.Hour)
	_, err := c.env.Pool.Exec(context.Background(), `
		CREATE FUNCTION refuse_token_change() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW."ApiTokenSealed" IS DISTINCT FROM OLD."ApiTokenSealed" THEN RAISE EXCEPTION 'the store is down'; END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER refuse_token_change BEFORE UPDATE ON "Repositories" FOR EACH ROW EXECUTE FUNCTION refuse_token_change();`)
	require.NoError(t, err)
	pass, err := c.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Failed)
	assert.Equal(t, 1, c.fake.rotations)
	assert.Equal(t, "gitlab_token_lost", c.state(t))
	c.env.Clock.Advance(time.Hour)
	_, err = c.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, c.fake.rotations, "the lost row is not rotated again")
}

func TestAnUnusableTokenAcceptsTheWebhookWithoutTheHeadCheckAndSaysSo(t *testing.T) {
	for name, status := range map[string]int{"401": http.StatusUnauthorized, "403": http.StatusForbidden} {
		t.Run(name, func(t *testing.T) {
			c := newConnected(t)
			c.fake.selfGone = status == http.StatusForbidden
			c.fake.failWith("GET /repository/branches/main", failure{Status: status})
			res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000091", "refs/heads/main", sha)
			require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
			assert.Len(t, c.triggers.Received(), 1)
			assert.Equal(t, 1, c.notes(t))
			assert.Equal(t, "gitlab_token_lost", c.state(t))
			assert.Contains(t, auditData(t, c.world), "project.repository_token_lost")

			c.fake.reset()
			res = c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000092", "refs/heads/main", otherSha)
			require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
			assert.Len(t, c.triggers.Received(), 2, "later webhooks are accepted without asking GitLab again")
			assert.Empty(t, c.fake.calls)
		})
	}
}

func TestServerErrorsAndDroppedConnectionsKeepTheWebhookRetryable(t *testing.T) {
	cases := map[string]failure{
		"500":     {Status: http.StatusInternalServerError},
		"429":     {Status: http.StatusTooManyRequests, RetryAfter: "5"},
		"dropped": {Drop: true},
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			c := newConnected(t)
			c.fake.failWith("GET /repository/branches/main", f)
			res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-0000000000a1", "refs/heads/main", sha)
			requireError(t, res, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
			assert.Equal(t, 0, c.deliveries(t))
			assert.Equal(t, "ready", c.state(t), "a transient failure never marks the token lost")
		})
	}
}

func TestADuplicateDeliveryCostsNoGitLabCall(t *testing.T) {
	c := newConnected(t)
	require.Equal(t, http.StatusAccepted, c.push(c.secret, "b7a1c3e2-0000-4000-8000-0000000000b1", "refs/heads/main", sha).Status)
	c.fake.reset()
	again := c.push(c.secret, "b7a1c3e2-0000-4000-8000-0000000000b1", "refs/heads/main", sha)
	require.Equal(t, http.StatusOK, again.Status, string(again.Raw))
	assert.Empty(t, c.fake.calls)
}

func TestUnlinkingAndAFailedLinkRevokeTheProjectTokenAtGitLab(t *testing.T) {
	c := newConnected(t)
	token := c.fake.projTok
	require.Equal(t, http.StatusOK, c.owner.Do(apptest.Request{Method: http.MethodDelete, Path: c.path("")}).Status)
	revoke := c.fake.called(http.MethodDelete, "/personal_access_tokens/self")
	require.Len(t, revoke, 1)
	assert.Equal(t, "Bearer "+token, revoke[0].Auth)

	g := newGitLabWorld(t)
	g.register(t)
	g.fake.onHook = func() { g.env.SeedSSHRepository(g.org, g.project, uuid.MustParse(g.owner.UserID)) }
	state, code := g.authorize(t)
	requireError(t, g.callback(g.owner, state, code), http.StatusConflict, "REPOSITORY_ALREADY_LINKED")
	assert.Len(t, g.fake.called(http.MethodDelete, "/personal_access_tokens/self"), 1, "the project token made before the failed insert is revoked")
}

func TestATokenWithoutAnApplicationIsRefused(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	g.fake.noUID = true
	state, code := g.authorize(t)
	requireError(t, g.callback(g.owner, state, code), http.StatusBadRequest, "GITLAB_FLOW_INVALID")
	assert.Empty(t, g.fake.called(http.MethodPost, "/deploy_keys"))
	assert.True(t, g.fake.revoked)
}

func TestASshHostThatIsNotTheGitLabHostIsRefusedBeforeAnythingIsCreated(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	g.fake.sshHost = "other.example.test"
	state, code := g.authorize(t)
	requireError(t, g.callback(g.owner, state, code), http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	assert.Empty(t, g.fake.called(http.MethodPost, "/deploy_keys"))
	assert.Equal(t, 0, g.env.CountRows(`SELECT count(*) FROM "Repositories"`))
	assert.True(t, g.fake.revoked)
}
