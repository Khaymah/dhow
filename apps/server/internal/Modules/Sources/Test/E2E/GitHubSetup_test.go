package e2e_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

func TestTheManifestFlowMakesTheAppOnceAndAsksForNothingWideOrStatuses(t *testing.T) {
	w := newGitHubWorld(t)
	none := w.owner.Get(instanceGitHub)
	require.Equal(t, http.StatusOK, none.Status, string(none.Raw))
	var before appView
	none.Decode(t, &before)
	assert.False(t, before.Configured)
	assert.Equal(t, apptest.PublicOrigin+"/webhooks/github", before.WebhookUrl)

	res, m := w.startManifest(t)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	target, err := url.Parse(m.PostUrl)
	require.NoError(t, err)
	assert.Equal(t, "github.com", target.Host)
	assert.Equal(t, "/settings/apps/new", target.Path)

	var manifest struct {
		HookAttributes     struct{ Url string }
		DefaultPermissions map[string]string `json:"default_permissions"`
		DefaultEvents      []string          `json:"default_events"`
		Public             bool
	}
	require.NoError(t, json.Unmarshal([]byte(m.Manifest), &manifest))
	assert.Equal(t, map[string]string{"contents": "read", "metadata": "read", "checks": "write", "pull_requests": "read", "members": "read"}, manifest.DefaultPermissions)
	assert.NotContains(t, manifest.DefaultPermissions, "statuses")
	assert.ElementsMatch(t, []string{"push", "pull_request", "check_run"}, manifest.DefaultEvents)
	assert.False(t, manifest.Public)
	assert.Contains(t, m.Manifest, apptest.PublicOrigin+"/webhooks/github")

	state := stateOf(t, m.PostUrl)
	done := w.finishManifest(w.owner, "good-code", state)
	require.Equal(t, http.StatusOK, done.Status, string(done.Raw))
	var app appView
	done.Decode(t, &app)
	require.True(t, app.Configured)
	assert.Equal(t, fakeAppID, *app.AppId)
	assert.Equal(t, fakeAppSlug, *app.Slug)
	assert.Equal(t, "https://github.com/apps/"+fakeAppSlug+"/installations/new", *app.InstallUrl)
	for _, secret := range []string{w.fake.clientSecret, w.fake.webhookSecret, "PRIVATE KEY"} {
		assert.NotContains(t, string(done.Raw), secret)
	}
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "GitHubApps" WHERE NOT "IsDeleted"`))

	again := w.finishManifest(w.owner, "good-code", state)
	requireError(t, again, http.StatusBadRequest, "GITHUB_SETUP_INVALID")
	second, _ := w.startManifest(t)
	requireError(t, second, http.StatusConflict, "GITHUB_APP_EXISTS")
}

func TestAManifestStateIsSingleUseShortLivedAndOfItsOwnKind(t *testing.T) {
	w := newGitHubWorld(t)
	res, m := w.startManifest(t)
	require.Equal(t, http.StatusOK, res.Status)
	requireError(t, w.finishManifest(w.owner, "good-code", "not-a-state"), http.StatusBadRequest, "GITHUB_SETUP_INVALID")

	w.env.Clock.Advance(11 * time.Minute)
	requireError(t, w.finishManifest(w.owner, "good-code", stateOf(t, m.PostUrl)), http.StatusBadRequest, "GITHUB_SETUP_INVALID")
	assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "GitHubApps"`))

	_, fresh := w.startManifest(t)
	requireError(t, w.finishManifest(w.owner, "wrong-code", stateOf(t, fresh.PostUrl)), http.StatusBadRequest, "GITHUB_SETUP_INVALID")
	assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "GitHubApps"`))

	w.createApp(t)
	installState := w.startInstall(t, w.owner, w.org)
	w.grant("c1", fakeInstallID)
	removed := w.owner.Do(apptest.Request{Method: http.MethodPost, Path: instanceGitHub + "/remove"})
	require.Equal(t, http.StatusOK, removed.Status, string(removed.Raw))
	_, afterRemoval := w.startManifest(t)
	requireError(t, w.finishManifest(w.owner, "good-code", installState), http.StatusBadRequest, "GITHUB_SETUP_INVALID")
	assert.NotEmpty(t, afterRemoval.PostUrl)
}

func TestOnlyTheInstanceOwnerCanTouchTheAppAndNoAnonymousCallGetsIn(t *testing.T) {
	w := newGitHubWorld(t)
	member := w.env.SeedUser(w.org, "member@example.com", "a long unusual passphrase 91", "admin")
	require.NotEmpty(t, member)
	c, login := w.env.Login("member@example.com", "a long unusual passphrase 91")
	require.Equal(t, http.StatusOK, login.Status, string(login.Raw))
	res := c.Get(instanceGitHub)
	assert.Equal(t, http.StatusForbidden, res.Status, string(res.Raw))
	anonymous := w.env.Do(apptest.Request{Method: http.MethodGet, Path: instanceGitHub})
	assert.Equal(t, http.StatusUnauthorized, anonymous.Status, string(anonymous.Raw))
}

func TestABoundInstallationIsProvenWithTheUsersTokenAndTheTheftCasesAreRefused(t *testing.T) {
	w := newGitHubWorld(t)
	requireError(t, w.owner.Do(apptest.Request{Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/git-connections/github/install")}),
		http.StatusConflict, "GITHUB_APP_NOT_CONFIGURED")
	w.createApp(t)
	w.fake.Set(func(f *fakeGitHub) {
		f.installs[5502] = &fakeInstall{Login: "victim", AccountID: 79, Type: "Organization"}
	})

	w.grant("c1", fakeInstallID)
	first := w.finishInstall(w.owner, w.org, fakeInstallID, "c1", w.startInstall(t, w.owner, w.org))
	require.Equal(t, http.StatusCreated, first.Status, string(first.Raw))
	var conn connectionView
	first.Decode(t, &conn)
	assert.Equal(t, "github", conn.Provider)
	assert.Equal(t, "active", conn.State)
	assert.Equal(t, "acme", *conn.AccountLogin)
	assert.Equal(t, fakeInstallID, *conn.InstallationId)
	assert.Equal(t, 1, len(w.fake.Calls(http.MethodGet, "/user/installations")))

	w.grant("c2", fakeInstallID)
	again := w.finishInstall(w.owner, w.org, fakeInstallID, "c2", w.startInstall(t, w.owner, w.org))
	require.Equal(t, http.StatusOK, again.Status, string(again.Raw))
	var same connectionView
	again.Decode(t, &same)
	assert.Equal(t, conn.Id, same.Id)

	w.grant("c3", fakeInstallID)
	stolen := w.finishInstall(w.owner, w.org, 5502, "c3", w.startInstall(t, w.owner, w.org))
	requireError(t, stolen, http.StatusForbidden, "GITHUB_INSTALLATION_NOT_YOURS")
	assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "InstallationId" = 5502`))

	requireError(t, w.finishInstall(w.owner, w.org, fakeInstallID, "never-granted", w.startInstall(t, w.owner, w.org)),
		http.StatusBadRequest, "GITHUB_SETUP_INVALID")
	requireError(t, w.finishInstall(w.owner, w.org, fakeInstallID, "c2", "forged-state"), http.StatusBadRequest, "GITHUB_SETUP_INVALID")
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "GitConnections"`))
}

func TestAnInstallationBoundToAnotherOrganizationCannotBeBoundAgain(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	w.connect(t, "c1")

	other := w.env.SeedOrganization("Other", "other")
	w.env.SeedUser(other, "boss@example.com", "a long unusual passphrase 92", "owner")
	boss, login := w.env.Login("boss@example.com", "a long unusual passphrase 92")
	require.Equal(t, http.StatusOK, login.Status, string(login.Raw))

	w.grant("c2", fakeInstallID)
	res := w.finishInstall(boss, other, fakeInstallID, "c2", w.startInstall(t, boss, other))
	requireError(t, res, http.StatusConflict, "GITHUB_INSTALLATION_TAKEN")
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "OrganizationId" = $1`, w.org))
	assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "OrganizationId" = $1`, other))

	list := boss.Get(apptest.OrgPath(other, "/git-connections"))
	require.Equal(t, http.StatusOK, list.Status, string(list.Raw))
	var rows []connectionView
	list.Decode(t, &rows)
	assert.Empty(t, rows)

	foreign := boss.Get(apptest.OrgPath(other, "/git-connections/"+w.connectionID(t)+"/repositories"))
	assert.Equal(t, http.StatusNotFound, foreign.Status, string(foreign.Raw))
	revoke := boss.Do(apptest.Request{Method: http.MethodPost, Path: apptest.OrgPath(other, "/git-connections/"+w.connectionID(t)+"/revoke")})
	assert.Equal(t, http.StatusNotFound, revoke.Status, string(revoke.Raw))
}

func (w ghWorld) connectionID(t *testing.T) string {
	t.Helper()
	list := w.owner.Get(w.connectionsPath(""))
	require.Equal(t, http.StatusOK, list.Status, string(list.Raw))
	var rows []connectionView
	list.Decode(t, &rows)
	require.Len(t, rows, 1)
	return rows[0].Id
}

func TestASuspendedInstallationIsNotBoundAndAnInstallStateBelongsToItsStarter(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Suspended = true })
	w.grant("c1", fakeInstallID)
	res := w.finishInstall(w.owner, w.org, fakeInstallID, "c1", w.startInstall(t, w.owner, w.org))
	requireError(t, res, http.StatusConflict, "GIT_CONNECTION_UNAVAILABLE")
	assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "GitConnections"`))

	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Suspended = false })
	w.grant("c2", fakeInstallID)
	state := w.startInstall(t, w.owner, w.org)
	w.env.SeedUser(w.org, "other@example.com", "a long unusual passphrase 93", "owner")
	thief, login := w.env.Login("other@example.com", "a long unusual passphrase 93")
	require.Equal(t, http.StatusOK, login.Status, string(login.Raw))
	requireError(t, w.finishInstall(thief, w.org, fakeInstallID, "c2", state), http.StatusBadRequest, "GITHUB_SETUP_INVALID")
	ok := w.finishInstall(w.owner, w.org, fakeInstallID, "c2", state)
	require.Equal(t, http.StatusCreated, ok.Status, "the state stays valid for its starter after another user failed: %s", ok.Raw)
}

func TestTheCallsToGitHubCarryTheVersionHeaderAndTheAppTokenIsASignedJWT(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	c := w.connect(t, "c1")
	assert.NotEmpty(t, c.Id)
	list := w.owner.Get(w.connectionsPath("/" + c.Id + "/repositories"))
	require.Equal(t, http.StatusOK, list.Status, string(list.Raw))
	var page struct {
		Repositories []struct {
			ExternalId, FullName, DefaultBranch string
			Private                             bool
		}
	}
	list.Decode(t, &page)
	repos := page.Repositories
	require.Len(t, repos, 1)
	assert.Equal(t, "7001", repos[0].ExternalId)
	assert.Equal(t, fakeRepoName, repos[0].FullName)
	assert.Equal(t, "main", repos[0].DefaultBranch)

	minted := w.fake.Calls(http.MethodPost, "/app/installations/")
	require.NotEmpty(t, minted)
	claims, ok := w.fake.verifyJWT(minted[0].Bearer)
	require.True(t, ok, "the fake accepts only an RS256 token signed with the App key")
	assert.Equal(t, fakeAppID, claims["iss"])
	assert.LessOrEqual(t, claims["exp"]-claims["iat"], int64(600))
	assert.True(t, strings.HasPrefix(minted[0].Bearer, "eyJ"))
}
