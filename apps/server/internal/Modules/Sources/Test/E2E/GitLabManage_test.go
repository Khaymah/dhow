package e2e_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

func TestAGitLabRepositoryKeepsItsProviderWhenAnotherLinkOrRotationIsTried(t *testing.T) {
	c := newConnected(t)
	managed := "REPOSITORY_MANAGED_BY_PROVIDER"
	requireError(t, c.post(c.owner, "rotate-deploy-key", nil), http.StatusConflict, managed)
	requireError(t, c.post(c.owner, "rotate-webhook-secret", nil), http.StatusConflict, managed)
	requireError(t, c.link(t, c.owner, "https://git.example.com/team/app.git"), http.StatusConflict, managed)
	assert.Equal(t, "gitlab", repo(t, c.owner.Get(c.path(""))).Provider)
	assert.Empty(t, c.fake.calls)
}

func TestAManualGitLabRepositoryRotatesItsWebhookSecretByHand(t *testing.T) {
	g := newGitLabWorld(t)
	l := linked(t, g.post(g.owner, "gitlab/manual", map[string]any{
		"BaseUrl": g.fake.base(), "Project": gitlabRemote, "CloneUrl": "ssh://git@" + gitlabHost + ":" + g.ssh.port + "/group/app.git",
	}), http.StatusCreated)
	require.Equal(t, http.StatusOK, g.post(g.owner, "confirm-host-key", map[string]string{"Fingerprint": g.ssh.fingerprint}).Status)

	rotated := g.post(g.owner, "rotate-webhook-secret", nil)
	require.Equal(t, http.StatusOK, rotated.Status, string(rotated.Raw))
	var again linkedView
	rotated.Decode(t, &again)
	require.NotNil(t, again.WebhookSecret)
	assert.NotEqual(t, *l.WebhookSecret, *again.WebhookSecret)

	c := connectedRepo{gitlabWorld: g, repo: l.Repository, secret: *again.WebhookSecret}
	requireError(t, c.push(*l.WebhookSecret, "b7a1c3e2-0000-4000-8000-000000000041", "refs/heads/main", sha), http.StatusUnauthorized, "WEBHOOK_REJECTED")
	res := c.push(*again.WebhookSecret, "b7a1c3e2-0000-4000-8000-000000000042", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Empty(t, g.fake.calls, "a manual repository never calls the GitLab API")
}

func TestTheProjectTokenIsRenewedBeforeItExpiresAndTheOldOneIsGone(t *testing.T) {
	c := newConnected(t)
	pass, err := c.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, pass.Renewed+pass.Failed, "a token with a year left is left alone")

	old := c.fake.projTok
	_, err = c.env.Pool.Exec(context.Background(), `UPDATE "Repositories" SET "ApiTokenExpiresAt" = $1`, c.env.Clock.Now().Add(10*24*time.Hour))
	require.NoError(t, err)
	pass, err = c.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Renewed)
	assert.NotEqual(t, old, c.fake.projTok)
	rotate := c.fake.called(http.MethodPost, "/access_tokens/self/rotate")
	require.Len(t, rotate, 1)
	assert.Equal(t, "Bearer "+old, rotate[0].Auth)
	assert.Equal(t, 1, c.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "ApiTokenExpiresAt" > $1`, c.env.Clock.Now().Add(300*24*time.Hour)))

	c.fake.reset()
	res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000051", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Equal(t, "Bearer "+c.fake.projTok, c.fake.called(http.MethodGet, "/repository/branches/main")[0].Auth, "the new token is the one in use")
	c.requireAbsent(t, "a project token", old, c.fake.projTok)
}

func TestARenewalGitLabRefusesIsReportedAndKeepsTheOldToken(t *testing.T) {
	c := newConnected(t)
	_, err := c.env.Pool.Exec(context.Background(), `UPDATE "Repositories" SET "ApiTokenExpiresAt" = $1`, c.env.Clock.Now().Add(5*24*time.Hour))
	require.NoError(t, err)
	c.fake.failWith("POST /access_tokens/self/rotate", failure{Status: http.StatusForbidden})
	pass, err := c.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Failed)
	c.fake.clearFailures()
	res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000061", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
}

func TestUnlinkingAGitLabRepositoryDropsItsProjectToken(t *testing.T) {
	c := newConnected(t)
	done := c.owner.Do(apptest.Request{Method: http.MethodDelete, Path: c.path("")})
	require.Equal(t, http.StatusOK, done.Status, string(done.Raw))
	assert.Equal(t, 0, c.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "ApiTokenSealed" IS NOT NULL AND NOT "IsDeleted"`))
	assert.Equal(t, 0, c.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "ApiTokenSealed" IS NOT NULL`))
	requireError(t, c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000071", "refs/heads/main", sha), http.StatusUnauthorized, "WEBHOOK_REJECTED")
}
