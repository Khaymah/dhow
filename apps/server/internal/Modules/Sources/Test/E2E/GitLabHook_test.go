package e2e_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
)

const otherSha = "fedcba9876543210fedcba9876543210fedcba98"

type connectedRepo struct {
	gitlabWorld
	repo   repoView
	secret string
}

func newConnected(t *testing.T) connectedRepo {
	t.Helper()
	g := newGitLabWorld(t)
	g.register(t)
	r := g.connect(t)
	secret := hookSecretOf(t, g.fake)
	confirm := g.post(g.owner, "confirm-host-key", map[string]string{"Fingerprint": g.ssh.fingerprint})
	require.Equal(t, http.StatusOK, confirm.Status, string(confirm.Raw))
	g.fake.reset()
	return connectedRepo{gitlabWorld: g, repo: r, secret: secret}
}

func gitlabBody(ref, checkout string) []byte {
	return []byte(`{"object_kind":"push","ref":"` + ref + `","checkout_sha":"` + checkout + `","user_username":"sara","project_id":77}`)
}

func gitlabHeaders(token, event, delivery string) map[string]string {
	h := map[string]string{"X-Gitlab-Event": event}
	if token != "" {
		h["X-Gitlab-Token"] = token
	}
	if delivery != "" {
		h["X-Gitlab-Event-UUID"] = delivery
	}
	return h
}

func (c connectedRepo) push(token, delivery, ref, checkout string) apptest.Response {
	return c.send(hookPath(c.repo), gitlabHeaders(token, "Push Hook", delivery), gitlabBody(ref, checkout))
}

func (c connectedRepo) outcomes(t *testing.T) map[string]int {
	t.Helper()
	rows, err := c.env.Pool.Query(context.Background(), `SELECT "Outcome" || ':' || coalesce("Reason", '') FROM "WebhookDeliveries"`)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out[s]++
	}
	return out
}

func TestARightGitLabTokenOnTheHeadTriggersOnceAndDuplicatesDoNothing(t *testing.T) {
	c := newConnected(t)
	res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000001", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	got := c.triggers.Received()
	require.Len(t, got, 1)
	assert.Equal(t, "gitlab", got[0].Provider)
	assert.Equal(t, "push", got[0].Event)
	assert.Equal(t, sha, got[0].Sha)
	assert.Equal(t, "sara", got[0].Actor)
	assert.Equal(t, c.project, got[0].ProjectID)

	again := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000001", "refs/heads/main", sha)
	require.Equal(t, http.StatusOK, again.Status, string(again.Raw))
	assert.Equal(t, "sources.webhook.duplicate", again.Message)
	assert.Len(t, c.triggers.Received(), 1)
	assert.Equal(t, 1, c.deliveries(t))

	c.fake.setHead("tags", "v1.0.0", sha)
	tag := c.send(hookPath(c.repo), gitlabHeaders(c.secret, "Tag Push Hook", "b7a1c3e2-0000-4000-8000-000000000002"), gitlabBody("refs/tags/v1.0.0", sha))
	require.Equal(t, http.StatusAccepted, tag.Status, string(tag.Raw))
	require.Len(t, c.triggers.Received(), 2)
	assert.Equal(t, "tag", c.triggers.Received()[1].Event)
	assert.Equal(t, "Bearer "+c.fake.projTok, c.fake.called(http.MethodGet, "/repository/tags/v1.0.0")[0].Auth)
}

func TestAWrongMissingOrMisplacedGitLabTokenGets401AndLeavesNoRow(t *testing.T) {
	c := newConnected(t)
	other := c.env.SeedProject(c.org, uuid.MustParse(c.owner.UserID))
	second := gitlabWorld{world: world{env: c.env, owner: c.owner, org: c.org, project: other, triggers: c.triggers}, fake: c.fake, ssh: c.ssh}
	manual := second.post(c.owner, "gitlab/manual", map[string]any{
		"BaseUrl": c.fake.base(), "Project": "group/second", "CloneUrl": "ssh://git@" + gitlabHost + ":" + c.ssh.port + "/group/second.git",
	})
	l := linked(t, manual, http.StatusCreated)

	cases := map[string]struct {
		path    string
		headers map[string]string
	}{
		"a wrong token":              {hookPath(c.repo), gitlabHeaders(strings.Repeat("a", 40), "Push Hook", "d1")},
		"no token":                   {hookPath(c.repo), gitlabHeaders("", "Push Hook", "d2")},
		"an empty token":             {hookPath(c.repo), map[string]string{"X-Gitlab-Token": "", "X-Gitlab-Event": "Push Hook"}},
		"the token of a second repo": {hookPath(c.repo), gitlabHeaders(*l.WebhookSecret, "Push Hook", "d3")},
		"a github signature":         {hookPath(c.repo), map[string]string{"X-Hub-Signature-256": "sha256=" + strings.Repeat("a", 64), "X-Gitlab-Event": "Push Hook"}},
		"an unknown hook":            {"/webhooks/gitlab/" + strings.Repeat("c", 32), gitlabHeaders(c.secret, "Push Hook", "d4")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			res := c.send(tc.path, tc.headers, gitlabBody("refs/heads/main", sha))
			requireError(t, res, http.StatusUnauthorized, "WEBHOOK_REJECTED")
		})
	}
	assert.Equal(t, 0, c.deliveries(t))
	assert.Empty(t, c.triggers.Received())
	assert.Empty(t, c.fake.calls, "a rejected webhook never reaches GitLab")
}

func TestAShaThatIsNotTheHeadOfTheRefIsSupersededAndStartsNothing(t *testing.T) {
	c := newConnected(t)
	c.fake.setHead("branches", "main", otherSha)
	res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000011", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Empty(t, c.triggers.Received())
	assert.Equal(t, map[string]int{"ignored:superseded": 1}, c.outcomes(t))

	c.fake.setHead("branches", "main", "")
	res = c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000012", "refs/heads/main", otherSha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Empty(t, c.triggers.Received(), "a branch that is gone at GitLab is superseded")
	assert.Equal(t, map[string]int{"ignored:superseded": 2}, c.outcomes(t))

	c.fake.setHead("branches", "main", sha)
	zero := strings.Repeat("0", 40)
	res = c.send(hookPath(c.repo), gitlabHeaders(c.secret, "Push Hook", "b7a1c3e2-0000-4000-8000-000000000013"),
		[]byte(`{"ref":"refs/heads/old","checkout_sha":null,"after":"`+zero+`"}`))
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	res = c.send(hookPath(c.repo), gitlabHeaders(c.secret, "Merge Request Hook", "b7a1c3e2-0000-4000-8000-000000000014"), []byte(`{"object_kind":"merge_request"}`))
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Empty(t, c.triggers.Received())
	out := c.outcomes(t)
	assert.Equal(t, 1, out["ignored:ref_deleted"])
	assert.Equal(t, 1, out["ignored:event_not_supported"])
}

func TestWhenGitLabCannotAnswerTheWebhookIsRefusedWithoutARecord(t *testing.T) {
	c := newConnected(t)
	c.fake.failWith("GET /repository/branches/main", failure{Status: http.StatusInternalServerError})
	res := c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000021", "refs/heads/main", sha)
	requireError(t, res, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
	assert.NotEmpty(t, res.Header.Get("Retry-After"))
	assert.Equal(t, 0, c.deliveries(t), "nothing is recorded, so the sender can retry the same delivery")

	c.fake.failWith("GET /repository/branches/main", failure{Status: http.StatusTooManyRequests, RetryAfter: "30"})
	requireError(t, c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000021", "refs/heads/main", sha), http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
	assert.Equal(t, 0, c.deliveries(t))

	c.fake.clearFailures()
	res = c.push(c.secret, "b7a1c3e2-0000-4000-8000-000000000021", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Len(t, c.triggers.Received(), 1)
}

func TestWithoutAProjectTokenTheHeadCheckIsOffAndTheWebhookStillWorks(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	g.fake.failWith("POST access_tokens", failure{Status: http.StatusForbidden})
	r := g.connect(t)
	secret := hookSecretOf(t, g.fake)
	require.Equal(t, http.StatusOK, g.post(g.owner, "confirm-host-key", map[string]string{"Fingerprint": g.ssh.fingerprint}).Status)
	g.fake.reset()
	c := connectedRepo{gitlabWorld: g, repo: r, secret: secret}

	c.fake.setHead("branches", "main", otherSha)
	res := c.push(secret, "b7a1c3e2-0000-4000-8000-000000000031", "refs/heads/main", sha)
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Len(t, c.triggers.Received(), 1, "the checkout decides later, as for a generic repository")
	assert.Empty(t, c.fake.calls)
}

func recordStatus(t *testing.T, c connectedRepo, run uuid.UUID, state string) {
	t.Helper()
	require.NoError(t, dbtx.Run(context.Background(), c.env.Pool, func(q *sqlc.Queries) error {
		return c.env.Wired.Sources.RecordStatus(context.Background(), q, sources.DesiredStatus{
			OrganizationID: c.org, RepositoryID: uuid.MustParse(c.repo.Id), RunID: run, Sha: sha, State: state, TargetURL: apptest.PublicOrigin + "/runs/1",
		})
	}))
}

func TestCommitStatusesGoToGitLabWithTheProjectTokenAndTheRightStates(t *testing.T) {
	c := newConnected(t)
	run := uuid.New()
	states := map[string]string{
		sources.StatusPending: "pending", sources.StatusRunning: "running", sources.StatusSuccess: "success",
		sources.StatusFailed: "failed", sources.StatusCanceled: "canceled",
	}
	for desired, want := range states {
		c.fake.reset()
		recordStatus(t, c, run, desired)
		pass, err := c.env.Wired.Sources.SendStatuses(context.Background())
		require.NoError(t, err)
		assert.Equal(t, 1, pass.Sent, desired)
		calls := c.fake.called(http.MethodPost, "/statuses/"+sha)
		require.Len(t, calls, 1, desired)
		assert.Equal(t, "Bearer "+c.fake.projTok, calls[0].Auth)
		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(calls[0].Body), &body))
		assert.Equal(t, want, body["state"])
		assert.Equal(t, "dhow", body["name"])
		assert.Equal(t, apptest.PublicOrigin+"/runs/1", body["target_url"])
		c.env.Clock.Advance(time.Minute)
	}
}

func TestCommitStatusErrorsRetryAndATransitionRefusalIsNotAnError(t *testing.T) {
	c := newConnected(t)
	run := uuid.New()
	path := "POST /statuses/" + sha
	c.fake.failWith(path, failure{Status: http.StatusTooManyRequests, RetryAfter: "5"})
	recordStatus(t, c, run, sources.StatusRunning)
	pass, err := c.env.Wired.Sources.SendStatuses(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Failed, "a rate limit is retried later")
	assert.Equal(t, 1, c.env.CountRows(`SELECT count(*) FROM "CommitStatusReports" WHERE "LastError" IS NOT NULL AND "SentState" IS NULL`))

	c.fake.failWith(path, failure{Status: http.StatusBadRequest, Body: `{"message":"Cannot transition status via :run from :running"}`})
	c.env.Clock.Advance(time.Hour)
	pass, err = c.env.Wired.Sources.SendStatuses(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Sent, "a repeated state is already what GitLab shows")

	c.fake.failWith(path, failure{Status: http.StatusUnauthorized})
	recordStatus(t, c, run, sources.StatusSuccess)
	c.env.Clock.Advance(time.Hour)
	pass, err = c.env.Wired.Sources.SendStatuses(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Unneeded, "a refused token is marked lost and its reports are dropped")
	assert.Equal(t, "gitlab_token_lost", c.state(t))
}

func TestCommitStatusesAreNotSentForTheManualPathOrWithoutAProjectToken(t *testing.T) {
	g := newGitLabWorld(t)
	l := linked(t, g.post(g.owner, "gitlab/manual", map[string]any{
		"BaseUrl": g.fake.base(), "Project": gitlabRemote, "CloneUrl": "ssh://git@" + gitlabHost + ":" + g.ssh.port + "/group/app.git",
	}), http.StatusCreated)
	c := connectedRepo{gitlabWorld: g, repo: l.Repository}
	recordStatus(t, c, uuid.New(), sources.StatusSuccess)
	pass, err := g.env.Wired.Sources.SendStatuses(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Unneeded)
	assert.Empty(t, g.fake.calls)
}
