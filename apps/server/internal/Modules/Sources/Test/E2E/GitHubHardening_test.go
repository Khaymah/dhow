package e2e_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

func TestAPublicRepositoryOutsideTheInstallationCannotBeLinked(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	c := w.connect(t, "c1")
	res := w.owner.Do(putRequest(w.repoPath(), map[string]any{"ConnectionId": c.Id, "ExternalId": "9001"}))
	requireError(t, res, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "Repositories"`))
}

func TestARepositoryRemovedFromTheInstallationMintsNoCheckoutToken(t *testing.T) {
	w := newGitHubWorld(t)
	_, r := w.ready(t)
	repoID := uuid.MustParse(r.Id)
	w.fake.Set(func(f *fakeGitHub) { f.repoIDs = nil })
	cred, err := w.env.Wired.Sources.CheckoutCredential(t.Context(), w.org, w.project, repoID)
	require.Error(t, err)
	assert.Empty(t, cred.Secret)
}

func TestARenamedRepositoryIsReadAndClonedByItsIdAndNeverByItsOldName(t *testing.T) {
	w := newGitHubWorld(t)
	_, r := w.ready(t)
	repoID := uuid.MustParse(r.Id)
	w.fake.Set(func(f *fakeGitHub) {
		f.repoName = "acme/renamed"
		f.files[".dhow/pipeline.yml@"+sha] = "version: 1\n"
	})
	svc := w.env.Wired.Sources

	body, found, err := svc.FetchDefinition(t.Context(), w.org, repoID, sha, ".dhow/pipeline.yml")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "version: 1\n", string(body))

	cred, err := svc.CheckoutCredential(t.Context(), w.org, w.project, repoID)
	require.NoError(t, err)
	assert.Equal(t, "https://github.com/acme/renamed.git", cred.URL)
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "FullName" = 'acme/renamed' AND "CloneUrl" = 'https://github.com/acme/renamed.git'`))
	assert.Empty(t, w.fake.Calls(http.MethodGet, "/repos/acme/shop/"), "the old name is never requested")
}

func TestStartingTheSetupFlowsIsRateLimitedPerUser(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	limited := 0
	for range 25 {
		res := w.owner.Do(apptest.Request{Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/git-connections/github/install")})
		if res.Status == http.StatusTooManyRequests {
			limited++
		}
	}
	assert.Positive(t, limited)
	assert.LessOrEqual(t, limited, 25)
}

func TestConsumedAndExpiredSetupFlowsAreRetiredByMaintenance(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	w.connect(t, "c1")
	w.startInstall(t, w.owner, w.org)
	live := w.env.CountRows(`SELECT count(*) FROM "GitSetupFlows" WHERE NOT "IsDeleted"`)
	require.Equal(t, 3, live)

	res, err := w.env.Wired.Sources.Maintain(t.Context())
	require.NoError(t, err)
	require.False(t, res.Skipped)
	assert.Equal(t, int64(2), res.RetiredFlows)
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "GitSetupFlows" WHERE NOT "IsDeleted"`))

	w.env.Clock.Advance(11 * time.Minute)
	res, err = w.env.Wired.Sources.Maintain(t.Context())
	require.NoError(t, err)
	assert.Equal(t, int64(1), res.RetiredFlows)
	assert.Equal(t, 3, w.env.CountRows(`SELECT count(*) FROM "GitSetupFlows"`), "rows are retired, never deleted")
}

func TestASuspendedInstallationDropsTheCachedAPIToken(t *testing.T) {
	w := newGitHubWorld(t)
	c, _ := w.ready(t)
	list := func() {
		res := w.owner.Get(w.connectionsPath("/" + c.Id + "/repositories"))
		require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	}
	list()
	cached := len(w.fake.Calls(http.MethodPost, "/app/installations/"))
	list()
	require.Equal(t, cached, len(w.fake.Calls(http.MethodPost, "/app/installations/")), "the token is cached")

	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Suspended = true })
	require.Equal(t, http.StatusAccepted, w.deliver("installation", "s-1", repoEnvelope(map[string]any{"action": "suspend"})).Status)
	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Suspended = false })
	require.Equal(t, http.StatusAccepted, w.deliver("installation", "s-2", repoEnvelope(map[string]any{"action": "unsuspend"})).Status)
	list()
	assert.Equal(t, cached+1, len(w.fake.Calls(http.MethodPost, "/app/installations/")), "a fresh token is minted after the suspension")
}
