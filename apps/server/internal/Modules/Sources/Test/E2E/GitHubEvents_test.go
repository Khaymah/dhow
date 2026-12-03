package e2e_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

var headAfter = strings.Repeat("a", 40)

func (w ghWorld) reasons(t *testing.T) map[string]string {
	t.Helper()
	rows, err := w.env.Pool.Query(t.Context(), `SELECT "DeliveryId", COALESCE("Reason", '') FROM "WebhookDeliveries" WHERE "Provider" = 'github'`)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, reason string
		require.NoError(t, rows.Scan(&id, &reason))
		out[id] = reason
	}
	require.NoError(t, rows.Err())
	return out
}

func (w ghWorld) pull(number int, headSha string, headRepo int64) map[string]any {
	return map[string]any{
		"number": number, "state": "open",
		"head": map[string]any{"ref": "feature", "sha": headSha, "repo": map[string]any{"id": headRepo}},
		"base": map[string]any{"ref": "main", "sha": sha, "repo": map[string]any{"id": fakeRepoID}},
	}
}

func TestARepositoryIsLinkedThroughAConnectionAndNeedsNoCloneUrl(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	c := w.connect(t, "c1")

	missing := w.owner.Do(putRequest(w.repoPath(), map[string]any{"ConnectionId": c.Id, "ExternalId": "9999"}))
	requireError(t, missing, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	noConnection := w.owner.Do(putRequest(w.repoPath(), map[string]any{"ConnectionId": uuid.NewString(), "ExternalId": "7001"}))
	assert.Equal(t, http.StatusNotFound, noConnection.Status, string(noConnection.Raw))

	r := w.linkRepo(t, c)
	assert.Equal(t, "github", r.Provider)
	assert.Equal(t, fakeRepoName, r.FullName)
	assert.Equal(t, "main", r.DefaultBranch)
	assert.Equal(t, "https://github.com/acme/shop.git", r.CloneUrl)
	assert.Equal(t, "https", r.Transport)
	assert.Equal(t, apptest.PublicOrigin+"/webhooks/github", r.WebhookUrl)
	assert.Equal(t, "ready", r.State)

	again := w.owner.Do(putRequest(w.repoPath(), map[string]any{"ConnectionId": c.Id, "ExternalId": "7001"}))
	require.Equal(t, http.StatusOK, again.Status, string(again.Raw))

	w.fake.Set(func(f *fakeGitHub) {
		f.installs[5502] = &fakeInstall{Login: "acme2", AccountID: 78, Type: "Organization"}
	})
	w.grant("c2", 5502)
	other := w.finishInstall(w.owner, w.org, 5502, "c2", w.startInstall(t, w.owner, w.org))
	require.Equal(t, http.StatusCreated, other.Status, string(other.Raw))
	var oc connectionView
	other.Decode(t, &oc)
	different := w.owner.Do(putRequest(w.repoPath(), map[string]any{"ConnectionId": oc.Id, "ExternalId": "7001"}))
	requireError(t, different, http.StatusConflict, "REPOSITORY_ALREADY_LINKED")
}

func TestASignedPushOnTheHeadStartsOneRunAndAReplayStartsNone(t *testing.T) {
	w := newGitHubWorld(t)
	_, r := w.ready(t)

	res := w.deliver("push", "d-1", pushBody("refs/heads/main", sha))
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	got := w.triggers.Received()
	require.Len(t, got, 1)
	assert.Equal(t, "github", got[0].Provider)
	assert.Equal(t, "push", got[0].Event)
	assert.Equal(t, "refs/heads/main", got[0].Ref)
	assert.Equal(t, sha, got[0].Sha)
	assert.Equal(t, "sara", got[0].Actor)
	assert.Equal(t, w.project, got[0].ProjectID)
	assert.Equal(t, r.Id, got[0].RepositoryID.String())

	again := w.deliver("push", "d-1", pushBody("refs/heads/main", sha))
	require.Equal(t, http.StatusOK, again.Status, string(again.Raw))
	assert.Equal(t, "sources.webhook.duplicate", again.Message)
	assert.Len(t, w.triggers.Received(), 1)
	assert.Equal(t, 1, w.deliveries(t))
}

func TestAPushThatIsNotTheHeadAnymoreIsRecordedAsSupersededAndStartsNothing(t *testing.T) {
	w := newGitHubWorld(t)
	w.ready(t)

	res := w.deliver("push", "old", pushBody("refs/heads/main", headAfter))
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Empty(t, w.triggers.Received())
	assert.Equal(t, "superseded", w.reasons(t)["old"])

	w.fake.Set(func(f *fakeGitHub) { f.heads["refs/heads/main"] = headAfter })
	later := pushBody("refs/heads/main", headAfter)
	later["before"] = sha
	fresh := w.deliver("push", "new", later)
	require.Equal(t, http.StatusAccepted, fresh.Status, string(fresh.Raw))
	got := w.triggers.Received()
	require.Len(t, got, 1)
	assert.Equal(t, headAfter, got[0].Sha, "the sha comes from the provider API, not from the payload alone")

	gone := w.deliver("push", "gone", pushBody("refs/heads/removed", sha))
	require.Equal(t, http.StatusAccepted, gone.Status, string(gone.Raw))
	assert.Equal(t, "ref_deleted", w.reasons(t)["gone"])
	assert.Len(t, w.triggers.Received(), 1)
}

func TestAPullRequestTakesItsShaFromTheAPIAndMarksAForkByItsOrigin(t *testing.T) {
	w := newGitHubWorld(t)
	w.ready(t)
	w.fake.Set(func(f *fakeGitHub) {
		f.pulls[7] = w.pull(7, headAfter, fakeRepoID)
		f.pulls[8] = w.pull(8, headAfter, 424242)
	})
	event := func(n int, claimed string) map[string]any {
		return repoEnvelope(map[string]any{"action": "opened", "number": n, "pull_request": map[string]any{"head": map[string]any{"sha": claimed}}})
	}

	same := w.deliver("pull_request", "pr-7", event(7, headAfter))
	require.Equal(t, http.StatusAccepted, same.Status, string(same.Raw))
	fork := w.deliver("pull_request", "pr-8", event(8, headAfter))
	require.Equal(t, http.StatusAccepted, fork.Status, string(fork.Raw))
	stale := w.deliver("pull_request", "pr-7-stale", event(7, sha))
	require.Equal(t, http.StatusAccepted, stale.Status, string(stale.Raw))

	got := w.triggers.Received()
	require.NotEmpty(t, got)
	origins := map[int]string{}
	for _, g := range got {
		assert.Equal(t, "pull_request", g.Event)
		assert.Equal(t, headAfter, g.Sha)
		assert.Equal(t, "refs/heads/main", g.BaseRef)
		origins[g.PrNumber] = string(g.Origin)
	}
	assert.NotEqual(t, origins[7], origins[8], "a fork and the same repository are told apart by the API, not by the payload")
	assert.Equal(t, "superseded", w.reasons(t)["pr-7-stale"])
}

func TestABadSignatureGetsTheSameRefusalWhateverTheReason(t *testing.T) {
	w := newGitHubWorld(t)
	body := []byte(`{"zen":"x"}`)
	noApp := w.deliverRaw("ping", "d-0", body, "sha256="+strings.Repeat("0", 64))
	requireError(t, noApp, http.StatusUnauthorized, "WEBHOOK_REJECTED")

	w.ready(t)
	wrong := w.deliverRaw("ping", "d-1", body, "sha256="+strings.Repeat("0", 64))
	requireError(t, wrong, http.StatusUnauthorized, "WEBHOOK_REJECTED")
	assert.Equal(t, noApp.Raw, wrong.Raw)

	signed := w.sign(body)
	changed := w.deliverRaw("ping", "d-2", []byte(`{"zen":"y"}`), signed)
	requireError(t, changed, http.StatusUnauthorized, "WEBHOOK_REJECTED")
	bare := w.deliverRaw("ping", "d-3", body, strings.TrimPrefix(signed, "sha256="))
	requireError(t, bare, http.StatusUnauthorized, "WEBHOOK_REJECTED")
	assert.Empty(t, w.triggers.Received())
	assert.Equal(t, 0, w.deliveries(t))
}

func TestACheckRunRerequestIsIgnoredWithItsOwnReason(t *testing.T) {
	w := newGitHubWorld(t)
	w.ready(t)
	res := w.deliver("check_run", "cr-1", repoEnvelope(map[string]any{"action": "rerequested", "check_run": map[string]any{"id": 1}}))
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	assert.Equal(t, "rerun_not_supported", w.reasons(t)["cr-1"])
	assert.Empty(t, w.triggers.Received())
}

func TestAnInstallationEventIsDecidedByAskingGitHubSoAForgedOneChangesNothing(t *testing.T) {
	w := newGitHubWorld(t)
	c, _ := w.ready(t)
	deleted := repoEnvelope(map[string]any{"action": "deleted"})

	forged := w.deliver("installation", "i-1", deleted)
	require.Equal(t, http.StatusAccepted, forged.Status, string(forged.Raw))
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "Id" = $1 AND "State" = 'active'`, c.Id))

	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Suspended = true })
	suspended := w.deliver("installation", "i-2", repoEnvelope(map[string]any{"action": "suspend"}))
	require.Equal(t, http.StatusAccepted, suspended.Status, string(suspended.Raw))
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "Id" = $1 AND "State" = 'suspended'`, c.Id))
	assert.Equal(t, "connection_suspended", w.repoState(t))

	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Suspended = false })
	w.deliver("installation", "i-3", repoEnvelope(map[string]any{"action": "unsuspend"}))
	assert.Equal(t, "ready", w.repoState(t))

	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Deleted = true })
	real := w.deliver("installation", "i-4", deleted)
	require.Equal(t, http.StatusAccepted, real.Status, string(real.Raw))
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "Id" = $1 AND "State" = 'revoked'`, c.Id))
	assert.Equal(t, "connection_revoked", w.repoState(t))
}

func (w ghWorld) repoState(t *testing.T) string {
	t.Helper()
	res := w.owner.Get(w.repoPath())
	return repo(t, res).State
}

func TestAnOutageOrARateLimitAtGitHubMakesGitHubRedeliverAndRecordsNothing(t *testing.T) {
	w := newGitHubWorld(t)
	w.ready(t)

	w.fake.Set(func(f *fakeGitHub) { f.limited = true })
	limited := w.deliver("push", "rl-1", pushBody("refs/heads/main", sha))
	requireError(t, limited, http.StatusTooManyRequests, "RATE_LIMITED")
	assert.Equal(t, "7", limited.Header.Get("Retry-After"))

	w.fake.Set(func(f *fakeGitHub) { f.limited = false; f.down = true })
	down := w.deliver("push", "down-1", pushBody("refs/heads/main", sha))
	assert.Equal(t, http.StatusServiceUnavailable, down.Status, string(down.Raw))
	assert.NotEmpty(t, down.Header.Get("Retry-After"))
	assert.Equal(t, 0, w.deliveries(t))
	assert.Empty(t, w.triggers.Received())

	w.fake.Set(func(f *fakeGitHub) { f.down = false })
	back := w.deliver("push", "down-1", pushBody("refs/heads/main", sha))
	require.Equal(t, http.StatusAccepted, back.Status, string(back.Raw))
	assert.Len(t, w.triggers.Received(), 1)
}

func putRequest(path string, body map[string]any) apptest.Request {
	return apptest.Request{Method: http.MethodPut, Path: path, Body: body}
}
