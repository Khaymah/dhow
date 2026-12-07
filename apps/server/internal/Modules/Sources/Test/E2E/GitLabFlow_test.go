package e2e_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

func hookSecretOf(t *testing.T, f *fakeGitLab) string {
	t.Helper()
	calls := f.called(http.MethodPost, "/hooks")
	require.Len(t, calls, 1)
	var body struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal([]byte(calls[0].Body), &body))
	require.NotEmpty(t, body.Token)
	return body.Token
}

func TestTheApplicationSecretIsWriteOnlyAndOnlyTheInstanceOwnerManagesIt(t *testing.T) {
	g := newGitLabWorld(t)
	res := g.saveApp(g.owner, g.fake.base(), g.fake.secret)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	assert.NotContains(t, string(res.Raw), g.fake.secret)
	assert.Contains(t, string(res.Raw), redirectURI)

	list := g.owner.Get(applicationsPath)
	require.Equal(t, http.StatusOK, list.Status, string(list.Raw))
	assert.NotContains(t, string(list.Raw), g.fake.secret)
	assert.Contains(t, string(list.Raw), gitlabClient)

	again := g.saveApp(g.owner, g.fake.base(), randomValue("rotated-secret-"))
	require.Equal(t, http.StatusOK, again.Status)
	assert.Equal(t, 1, g.env.CountRows(`SELECT count(*) FROM "GitLabApplications" WHERE NOT "IsDeleted"`))

	admin := g.env.SeedSession(g.env.SeedUser(g.org, "admin@example.com", "a long password for an admin", "admin"))
	requireError(t, g.saveApp(admin, g.fake.base(), g.fake.secret), http.StatusForbidden, "FORBIDDEN")
	requireError(t, admin.Get(applicationsPath), http.StatusForbidden, "FORBIDDEN")

	g.requireAbsent(t, "the application secret", g.fake.secret)
	assert.Contains(t, auditData(t, g.world), "gitlab")

	for name, body := range map[string]map[string]any{
		"a plain http address":  {"BaseUrl": "http://gitlab.example.test", "ClientId": "x", "ClientSecret": "y"},
		"credentials":           {"BaseUrl": "https://user:pw@gitlab.example.test", "ClientId": "x", "ClientSecret": "y"},
		"a query":               {"BaseUrl": "https://gitlab.example.test?a=1", "ClientId": "x", "ClientSecret": "y"},
		"a traversal":           {"BaseUrl": "https://gitlab.example.test/../x", "ClientId": "x", "ClientSecret": "y"},
		"an empty client id":    {"BaseUrl": "https://gitlab.example.test", "ClientId": "", "ClientSecret": "y"},
		"an empty secret":       {"BaseUrl": "https://gitlab.example.test", "ClientId": "x", "ClientSecret": ""},
		"a secret with newline": {"BaseUrl": "https://gitlab.example.test", "ClientId": "x", "ClientSecret": "a\nb"},
	} {
		t.Run(name, func(t *testing.T) {
			res := g.owner.Do(apptest.Request{Method: http.MethodPut, Path: applicationsPath, Body: body})
			requireError(t, res, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
		})
	}

	row := g.env.Pool.QueryRow(t.Context(), `SELECT "Id" FROM "GitLabApplications" WHERE NOT "IsDeleted"`)
	var id uuid.UUID
	require.NoError(t, row.Scan(&id))
	gone := g.owner.Do(apptest.Request{Method: http.MethodDelete, Path: applicationsPath + "/" + id.String()})
	require.Equal(t, http.StatusOK, gone.Status, string(gone.Raw))
	requireError(t, g.owner.Do(apptest.Request{Method: http.MethodDelete, Path: applicationsPath + "/" + id.String()}), http.StatusUnprocessableEntity, "GITLAB_APP_NOT_REGISTERED")
}

func TestConnectingGitLabCreatesTheKeyAndHookAndThrowsTheUserTokenAway(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	r := g.connect(t)

	assert.Equal(t, "gitlab", r.Provider)
	assert.Equal(t, gitlabRemote, r.FullName)
	assert.Equal(t, "main", r.DefaultBranch)
	assert.Equal(t, g.ssh.fingerprint, deref(r.PendingHostKeyFingerprint))
	require.NotNil(t, r.DeployKeyPublic)
	assert.Contains(t, r.WebhookUrl, "/webhooks/gitlab/")

	keysCalls := g.fake.called(http.MethodPost, "/deploy_keys")
	require.Len(t, keysCalls, 1)
	var key struct {
		Key     string `json:"key"`
		CanPush bool   `json:"can_push"`
	}
	require.NoError(t, json.Unmarshal([]byte(keysCalls[0].Body), &key))
	assert.False(t, key.CanPush, "the deploy key is read-only")
	assert.Equal(t, *r.DeployKeyPublic, key.Key)
	assert.Equal(t, "Bearer "+g.fake.userTok, keysCalls[0].Auth)

	secret := hookSecretOf(t, g.fake)
	hooks := g.fake.called(http.MethodPost, "/hooks")
	assert.Contains(t, hooks[0].Body, r.WebhookUrl)
	assert.Contains(t, hooks[0].Body, `"push_events":true`)
	assert.Contains(t, hooks[0].Body, `"tag_push_events":true`)
	assert.Contains(t, hooks[0].Body, `"merge_requests_events":false`)

	assert.True(t, g.fake.revoked, "the user token is revoked before the answer")
	assert.Len(t, g.fake.called(http.MethodPost, "/oauth/revoke"), 1)
	assert.Len(t, g.fake.called(http.MethodPost, "/access_tokens"), 1)

	assert.Equal(t, 1, g.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "SetupMode" = 'oauth' AND "ApiTokenSealed" IS NOT NULL AND "ApiTokenExpiresAt" IS NOT NULL`))
	assert.Equal(t, 0, g.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "TokenSealed" IS NOT NULL`))

	g.requireAbsent(t, "a token or secret", g.fake.userTok, g.fake.projTok, g.fake.secret, secret)
	got := g.owner.Get(g.path(""))
	require.Equal(t, http.StatusOK, got.Status)
	for _, v := range []string{g.fake.userTok, g.fake.projTok, g.fake.secret, secret} {
		assert.NotContains(t, string(got.Raw), v)
	}
	audit := auditData(t, g.world)
	assert.Contains(t, audit, "project.repository_linked")
	assert.NotContains(t, audit, g.fake.userTok)
	assert.NotContains(t, audit, g.fake.projTok)
}

func deref(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func TestAProjectTokenThatGitLabRefusesLeavesTheLinkWorkingWithoutStatuses(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	g.fake.failWith("POST access_tokens", failure{Status: http.StatusForbidden, Body: `{"message":"403 Forbidden"}`})
	r := g.connect(t)
	assert.Equal(t, "gitlab", r.Provider)
	assert.Equal(t, 0, g.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "ApiTokenSealed" IS NOT NULL`))
	assert.True(t, g.fake.revoked)
}

func TestATokenWithoutTheApiScopeOrWithLowAccessIsRefusedBeforeAnythingIsCreated(t *testing.T) {
	cases := map[string]struct {
		prepare func(f *fakeGitLab)
		status  int
		code    string
	}{
		"a read-only scope":     {func(f *fakeGitLab) { f.scopes = []string{"read_user"} }, http.StatusUnprocessableEntity, "GITLAB_SCOPE_MISSING"},
		"a developer":           {func(f *fakeGitLab) { f.level = 30 }, http.StatusUnprocessableEntity, "GITLAB_PROJECT_ACCESS"},
		"a project not found":   {func(f *fakeGitLab) { f.level = 0 }, http.StatusUnprocessableEntity, "GITLAB_PROJECT_ACCESS"},
		"a gitlab server error": {func(f *fakeGitLab) { f.failWith("GET /api/v4/projects/group%2Fapp", failure{Status: 500}) }, http.StatusBadGateway, "GITLAB_UNAVAILABLE"},
		"a gitlab rate limit": {func(f *fakeGitLab) {
			f.failWith("GET /api/v4/projects/group%2Fapp", failure{Status: 429, RetryAfter: "7"})
		}, http.StatusTooManyRequests, "RATE_LIMITED"},
		"a rejected code":      {func(f *fakeGitLab) { f.failWith("POST /oauth/token", failure{Status: 400}) }, http.StatusBadRequest, "GITLAB_FLOW_INVALID"},
		"an unavailable token": {func(f *fakeGitLab) { f.failWith("POST /oauth/token", failure{Status: 503}) }, http.StatusBadGateway, "GITLAB_UNAVAILABLE"},
		"a key gitlab refuses": {func(f *fakeGitLab) { f.failWith("POST deploy_keys", failure{Status: 400}) }, http.StatusBadGateway, "GITLAB_UNAVAILABLE"},
		"a key access denied":  {func(f *fakeGitLab) { f.failWith("POST deploy_keys", failure{Status: 403}) }, http.StatusUnprocessableEntity, "GITLAB_PROJECT_ACCESS"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := newGitLabWorld(t)
			g.register(t)
			tc.prepare(g.fake)
			state, code := g.authorize(t)
			res := g.callback(g.owner, state, code)
			requireError(t, res, tc.status, tc.code)
			assert.Equal(t, 0, g.env.CountRows(`SELECT count(*) FROM "Repositories"`), "nothing is linked")
			assert.Empty(t, g.fake.called(http.MethodPost, "/hooks"))
			if name == "a read-only scope" || name == "a developer" {
				assert.Empty(t, g.fake.called(http.MethodPost, "/deploy_keys"))
			}
			if name != "a rejected code" && name != "an unavailable token" {
				assert.True(t, g.fake.revoked, "the user token is revoked even when the link fails")
			}
			g.requireAbsent(t, "the user token", g.fake.userTok)
		})
	}
}

func TestARateLimitedAnswerCarriesTheRetryAfterOfGitLab(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	g.fake.failWith("GET /api/v4/projects/group%2Fapp", failure{Status: 429, RetryAfter: "7"})
	state, code := g.authorize(t)
	res := g.callback(g.owner, state, code)
	requireError(t, res, http.StatusTooManyRequests, "RATE_LIMITED")
	assert.Equal(t, "7", res.Header.Get("Retry-After"))
}

func TestTheFlowStateIsSingleUseBoundAndShortLived(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)

	requireError(t, g.callback(g.owner, "not-a-state", "code"), http.StatusBadRequest, "GITLAB_FLOW_INVALID")
	requireError(t, g.callback(g.owner, "", ""), http.StatusBadRequest, "GITLAB_FLOW_INVALID")

	state, code := g.authorize(t)
	other := g.env.SeedSession(g.env.SeedUser(g.org, "second@example.com", "a long password for an admin", "admin"))
	requireError(t, g.callback(other, state, code), http.StatusBadRequest, "GITLAB_FLOW_INVALID")

	wrongProject := g.env.SeedProject(g.org, uuid.MustParse(g.owner.UserID))
	res := g.owner.Do(apptest.Request{
		Method: http.MethodPost, Path: apptest.OrgPath(g.org, "/projects/"+wrongProject.String()+"/repository/gitlab/callback"),
		Body: map[string]any{"State": state, "Code": code},
	})
	requireError(t, res, http.StatusBadRequest, "GITLAB_FLOW_INVALID")

	expired, expiredCode := g.authorize(t)
	g.env.Clock.Advance(11 * time.Minute)
	requireError(t, g.callback(g.owner, expired, expiredCode), http.StatusBadRequest, "GITLAB_FLOW_INVALID")

	again, againCode := g.authorize(t)
	ok := g.callback(g.owner, again, againCode)
	require.Equal(t, http.StatusCreated, ok.Status, string(ok.Raw))
	requireError(t, g.callback(g.owner, again, againCode), http.StatusBadRequest, "GITLAB_FLOW_INVALID")
}

func TestStartingValidatesTheAddressTheProjectAndThePreconditions(t *testing.T) {
	g := newGitLabWorld(t)
	requireError(t, g.start(g.owner, g.fake.base(), gitlabRemote), http.StatusUnprocessableEntity, "GITLAB_APP_NOT_REGISTERED")
	g.register(t)
	for _, base := range []string{"http://gitlab.example.test", "https://u:p@gitlab.example.test", "https://gitlab.example.test?x=1", "gitlab.example.test", ""} {
		requireError(t, g.start(g.owner, base, gitlabRemote), http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	}
	for _, project := range []string{"", "a b", "x.git", "../x", "a//b", "-a", strings.Repeat("a", 600)} {
		requireError(t, g.start(g.owner, g.fake.base(), project), http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	}
	requireError(t, g.start(g.owner, "https://other.example.test", gitlabRemote), http.StatusUnprocessableEntity, "GITLAB_APP_NOT_REGISTERED")

	developer := g.env.SeedSession(g.env.SeedUser(g.org, "dev@example.com", "a long password for a developer", "developer"))
	requireError(t, g.start(developer, g.fake.base(), gitlabRemote), http.StatusForbidden, "FORBIDDEN")

	g.connect(t)
	requireError(t, g.start(g.owner, g.fake.base(), gitlabRemote), http.StatusConflict, "REPOSITORY_ALREADY_LINKED")
	choices := g.owner.Get(g.path("/gitlab/applications"))
	require.Equal(t, http.StatusOK, choices.Status, string(choices.Raw))
	assert.NotContains(t, string(choices.Raw), g.fake.secret)
}

func TestAFailedInsertRemovesTheKeyAndTheHookItMadeInGitLab(t *testing.T) {
	g := newGitLabWorld(t)
	g.register(t)
	user := uuid.MustParse(g.owner.UserID)
	g.fake.onHook = func() { g.env.SeedSSHRepository(g.org, g.project, user) }
	state, code := g.authorize(t)
	res := g.callback(g.owner, state, code)
	requireError(t, res, http.StatusConflict, "REPOSITORY_ALREADY_LINKED")
	assert.Len(t, g.fake.called(http.MethodDelete, "/hooks/101"), 0)
	assert.Len(t, g.fake.called(http.MethodPost, "/deploy_keys"), 1)
	assert.NotEmpty(t, g.fake.called(http.MethodDelete, "/deploy_keys/101"), "the key is removed")
	assert.Len(t, g.fake.called(http.MethodDelete, "/hooks/102"), 1, "the hook is removed")
	assert.True(t, g.fake.revoked)
}

func TestTheManualPathShowsTheSecretOnceAndCallsNoGitLabApi(t *testing.T) {
	g := newGitLabWorld(t)
	res := g.post(g.owner, "gitlab/manual", map[string]any{"BaseUrl": g.fake.base(), "Project": gitlabRemote, "CloneUrl": "ssh://git@" + gitlabHost + ":" + g.ssh.port + "/group/app.git"})
	l := linked(t, res, http.StatusCreated)
	require.NotNil(t, l.WebhookSecret)
	require.NotNil(t, l.Repository.DeployKeyPublic)
	assert.Contains(t, l.Repository.WebhookUrl, "/webhooks/gitlab/")
	assert.Empty(t, g.fake.calls, "the manual path never calls the GitLab API")
	assert.Equal(t, g.ssh.fingerprint, deref(l.Repository.PendingHostKeyFingerprint))

	got := g.owner.Get(g.path(""))
	require.Equal(t, http.StatusOK, got.Status)
	assert.NotContains(t, string(got.Raw), *l.WebhookSecret)
	g.requireAbsent(t, "the webhook secret", *l.WebhookSecret)
	assert.Equal(t, 0, g.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "ApiTokenSealed" IS NOT NULL`))

	requireError(t, g.post(g.owner, "gitlab/manual", map[string]any{"BaseUrl": g.fake.base(), "Project": gitlabRemote}), http.StatusConflict, "REPOSITORY_ALREADY_LINKED")
}

func TestManualInputIsValidated(t *testing.T) {
	g := newGitLabWorld(t)
	for name, body := range map[string]map[string]any{
		"a numeric project":  {"BaseUrl": g.fake.base(), "Project": "123"},
		"another host":       {"BaseUrl": g.fake.base(), "Project": gitlabRemote, "CloneUrl": "ssh://git@other.example.test/group/app.git"},
		"an https clone url": {"BaseUrl": g.fake.base(), "Project": gitlabRemote, "CloneUrl": "https://" + gitlabHost + "/group/app.git"},
		"a bad branch":       {"BaseUrl": g.fake.base(), "Project": gitlabRemote, "DefaultBranch": "a..b"},
		"a plain base":       {"BaseUrl": "http://" + gitlabHost, "Project": gitlabRemote},
	} {
		t.Run(name, func(t *testing.T) {
			requireError(t, g.post(g.owner, "gitlab/manual", body), http.StatusUnprocessableEntity, "VALIDATION_FAILED")
		})
	}
}

func TestAPrivateGitLabHostIsNeverCalled(t *testing.T) {
	g := newGitLabWorld(t)
	for _, host := range []string{"meta.example.test", "private.example.test", "mixed.example.test"} {
		res := g.saveApp(g.owner, "https://"+host, g.fake.secret)
		require.Equal(t, http.StatusOK, res.Status)
		state := g.start(g.owner, "https://"+host, gitlabRemote)
		require.Equal(t, http.StatusOK, state.Status, string(state.Raw))
		var f startedFlow
		state.Decode(t, &f)
		res = g.callback(g.owner, f.query(t).Get("state"), "code")
		assert.GreaterOrEqual(t, res.Status, http.StatusBadRequest, string(res.Raw))
	}
	assert.Empty(t, g.fake.calls, "no request reached the fake")
	assert.Equal(t, 0, g.env.CountRows(`SELECT count(*) FROM "Repositories"`))
}
