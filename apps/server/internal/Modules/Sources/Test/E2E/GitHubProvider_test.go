package e2e_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
)

func TestTheCheckoutCredentialIsMintedPerCallScopedToOneRepositoryWithContentsReadAndKeptNowhere(t *testing.T) {
	w := newGitHubWorld(t)
	_, r := w.ready(t)
	repoID := uuid.MustParse(r.Id)

	first, err := w.env.Wired.Sources.CheckoutCredential(t.Context(), w.org, w.project, repoID)
	require.NoError(t, err)
	assert.Equal(t, "token", first.Kind)
	assert.Equal(t, "https://github.com/acme/shop.git", first.URL)
	assert.True(t, len(first.Secret) > 0)

	minted := w.fake.Calls(http.MethodPost, "/app/installations/5501/access_tokens")
	last := minted[len(minted)-1]
	var body struct {
		RepositoryIDs []int64           `json:"repository_ids"`
		Permissions   map[string]string `json:"permissions"`
	}
	require.NoError(t, json.Unmarshal(last.Body, &body))
	assert.Equal(t, []int64{fakeRepoID}, body.RepositoryIDs)
	assert.Equal(t, map[string]string{"contents": "read"}, body.Permissions)
	claims, ok := w.fake.verifyJWT(last.Bearer)
	require.True(t, ok)
	assert.Equal(t, fakeAppID, claims["iss"])

	second, err := w.env.Wired.Sources.CheckoutCredential(t.Context(), w.org, w.project, repoID)
	require.NoError(t, err)
	assert.NotEqual(t, string(first.Secret), string(second.Secret), "every start gets its own token")
	assert.NotContains(t, mustJSON(t, first), string(first.Secret))
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

func TestACheckoutTokenWiderThanAskedForIsRefusedAndAClosedConnectionGivesNone(t *testing.T) {
	w := newGitHubWorld(t)
	c, r := w.ready(t)
	repoID := uuid.MustParse(r.Id)

	w.fake.Set(func(f *fakeGitHub) { f.widen = true })
	_, err := w.env.Wired.Sources.CheckoutCredential(t.Context(), w.org, w.project, repoID)
	assert.True(t, errors.Is(err, sources.ErrCheckoutScope), "got %v", err)

	w.fake.Set(func(f *fakeGitHub) { f.widen = false })
	revoke := w.owner.Do(apptest.Request{Method: http.MethodPost, Path: w.connectionsPath("/" + c.Id + "/revoke")})
	require.Equal(t, http.StatusOK, revoke.Status, string(revoke.Raw))
	mintedBefore := len(w.fake.Calls(http.MethodPost, "/app/installations/"))
	_, err = w.env.Wired.Sources.CheckoutCredential(t.Context(), w.org, w.project, repoID)
	require.Error(t, err)
	assert.Equal(t, mintedBefore, len(w.fake.Calls(http.MethodPost, "/app/installations/")), "no token is requested for a closed connection")
	assert.Equal(t, "connection_revoked", w.repoState(t))
}

func TestThePipelineDefinitionIsReadFromGitHubAtTheExactShaAndAnEscapingPathNeverLeaves(t *testing.T) {
	w := newGitHubWorld(t)
	_, r := w.ready(t)
	repoID := uuid.MustParse(r.Id)
	w.fake.Set(func(f *fakeGitHub) { f.files[".dhow/pipeline.yml@"+sha] = "version: 1\n" })
	svc := w.env.Wired.Sources

	body, found, err := svc.FetchDefinition(t.Context(), w.org, repoID, sha, ".dhow/pipeline.yml")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "version: 1\n", string(body))
	reads := w.fake.Calls(http.MethodGet, "/repositories/7001/contents/")
	require.Len(t, reads, 1)
	assert.Equal(t, "ref="+sha, reads[0].Query)
	assert.Equal(t, "application/vnd.github.raw+json", reads[0].Accept)

	_, found, err = svc.FetchDefinition(t.Context(), w.org, repoID, headAfter, ".dhow/pipeline.yml")
	require.NoError(t, err)
	assert.False(t, found)

	before := len(w.fake.Calls(http.MethodGet, "/repositories/7001/contents/"))
	for _, path := range []string{"../secret", ".dhow/../../x", "/etc/passwd", "a//b", "a\\b", ""} {
		_, _, err := svc.FetchDefinition(t.Context(), w.org, repoID, sha, path)
		assert.Error(t, err, path)
	}
	assert.Equal(t, before, len(w.fake.Calls(http.MethodGet, "/repositories/7001/contents/")), "a bad path is refused before any request")

	w.fake.Set(func(f *fakeGitHub) { f.limited = true })
	_, _, err = svc.FetchDefinition(t.Context(), w.org, repoID, sha, ".dhow/pipeline.yml")
	require.Error(t, err)
}

func TestARunIsReportedAsACheckRunWithASummaryAndNoLogsThenUpdatedInPlace(t *testing.T) {
	w := newGitHubWorld(t)
	_, r := w.ready(t)
	repoID := uuid.MustParse(r.Id)
	run := uuid.New()
	svc := w.env.Wired.Sources
	record := func(state string) {
		t.Helper()
		err := svc.RecordStatus(t.Context(), sqlc.New(w.env.Pool), sources.DesiredStatus{
			OrganizationID: w.org, RepositoryID: repoID, RunID: run, Sha: sha, State: state, TargetURL: "https://dhow.example.test/runs/1",
		})
		require.NoError(t, err)
	}

	record(sources.StatusRunning)
	pass, err := svc.SendStatuses(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Sent)
	runs := w.fake.Runs()
	require.Len(t, runs, 1)
	assert.Equal(t, "Dhow", runs[0].Payload["name"])
	assert.Equal(t, sha, runs[0].Payload["head_sha"])
	assert.Equal(t, run.String(), runs[0].Payload["external_id"])
	assert.Equal(t, "in_progress", runs[0].Payload["status"])
	output, ok := runs[0].Payload["output"].(map[string]any)
	require.True(t, ok)
	assert.NotEmpty(t, output["summary"])
	assert.Less(t, len(output["summary"].(string)), 200, "a sentence about the state, never a log")
	assert.NotContains(t, runs[0].Payload, "annotations")

	w.env.Clock.Advance(1)
	record(sources.StatusSuccess)
	pass, err = svc.SendStatuses(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Sent)
	runs = w.fake.Runs()
	require.Len(t, runs, 1, "the same check run is updated, not duplicated")
	assert.Equal(t, "completed", runs[0].Payload["status"])
	assert.Equal(t, "success", runs[0].Payload["conclusion"])
	assert.Len(t, w.fake.Calls(http.MethodPatch, "/repos/acme/shop/check-runs/"), 1)
	assert.Empty(t, w.fake.Calls(http.MethodPost, "/repos/acme/shop/statuses/"), "the statuses API is never used")
	assert.Empty(t, w.fake.Calls(http.MethodPost, "/repos/acme/shop/statuses"))
}

func TestAGuardedAddressIsNeverCalledEvenWhenTheNameLooksLikeGitHub(t *testing.T) {
	w := newGitHubWorldAt(t, "127.0.0.1")
	res, m := w.startManifest(t)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	done := w.finishManifest(w.owner, "good-code", stateOf(t, m.PostUrl))
	assert.GreaterOrEqual(t, done.Status, http.StatusBadRequest, string(done.Raw))
	assert.Empty(t, w.fake.AllBearers(), "the fake never saw a request")
	assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "GitHubApps"`))
}
