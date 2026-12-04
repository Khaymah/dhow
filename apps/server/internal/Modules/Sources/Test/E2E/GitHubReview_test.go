package e2e_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
)

func (w ghWorld) bindWith(t *testing.T, id int64, install fakeInstall, members map[string]fakeMember, tweak func(*fakeGitHub)) apptest.Response {
	t.Helper()
	code := "rv" + strconv.FormatInt(id, 10)
	w.fake.Set(func(f *fakeGitHub) { f.installs[id] = &install })
	w.grant(code, id)
	w.fake.Set(func(f *fakeGitHub) {
		f.members["user-"+code] = members
		tweak(f)
	})
	return w.finishInstall(w.owner, w.org, id, code, w.startInstall(t, w.owner, w.org))
}

func TestFailuresOfTheUserAndMembershipCallsRefuseTheBindingWithTheRightCode(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	person := fakeInstall{Login: "me", AccountID: 1000, Type: "User"}
	corp := fakeInstall{Login: "corp", AccountID: 1, Type: "Organization"}
	admin := map[string]fakeMember{"corp": {State: "active", Role: "admin"}}
	cases := []struct {
		name    string
		install fakeInstall
		members map[string]fakeMember
		tweak   func(*fakeGitHub)
		status  int
		code    string
	}{
		{"user answers 403", person, nil, func(f *fakeGitHub) { f.userStatus = http.StatusForbidden }, http.StatusForbidden, "GITHUB_INSTALLATION_NOT_YOURS"},
		{"user answers 503", person, nil, func(f *fakeGitHub) { f.userStatus = http.StatusServiceUnavailable }, http.StatusBadGateway, "GITHUB_REQUEST_FAILED"},
		{"user is rate limited", person, nil, func(f *fakeGitHub) { f.userStatus = http.StatusTooManyRequests }, http.StatusTooManyRequests, "RATE_LIMITED"},
		{"user has id 0", person, nil, func(f *fakeGitHub) { f.zeroUserID = true }, http.StatusBadGateway, "GITHUB_REQUEST_FAILED"},
		{"membership answers 503", corp, admin, func(f *fakeGitHub) { f.memberStatus = http.StatusServiceUnavailable }, http.StatusBadGateway, "GITHUB_REQUEST_FAILED"},
		{"membership is rate limited", corp, admin, func(f *fakeGitHub) { f.memberStatus = http.StatusTooManyRequests }, http.StatusTooManyRequests, "RATE_LIMITED"},
		{"membership answers 403", corp, admin, func(f *fakeGitHub) { f.memberStatus = http.StatusForbidden }, http.StatusConflict, "GITHUB_MEMBERS_PERMISSION_MISSING"},
		{"membership answers 404", corp, nil, func(*fakeGitHub) {}, http.StatusForbidden, "GITHUB_INSTALLATION_NOT_YOURS"},
		{"login case differs from the membership", fakeInstall{Login: "Corp", AccountID: 1, Type: "Organization"}, admin, func(*fakeGitHub) {}, http.StatusCreated, ""},
		{"another organization's membership", fakeInstall{Login: "corporation", AccountID: 2, Type: "Organization"}, admin, func(*fakeGitHub) {}, http.StatusForbidden, "GITHUB_INSTALLATION_NOT_YOURS"},
	}
	for i, c := range cases {
		id := int64(7000 + i)
		w.fake.Set(func(f *fakeGitHub) { f.userStatus, f.memberStatus, f.zeroUserID = 0, 0, false })
		res := w.bindWith(t, id, c.install, c.members, c.tweak)
		require.Equal(t, c.status, res.Status, "%s: %s", c.name, res.Raw)
		if c.code != "" {
			requireError(t, res, c.status, c.code)
			assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "InstallationId" = $1`, id), c.name)
		}
	}
	logs := w.env.Logs.String()
	assert.Equal(t, 1, strings.Count(logs, "Members: read"), "the missing permission is logged once")
	assert.NotContains(t, logs, "user-rv")
}

func TestAFailedRevocationStillBindsAndNeitherTheSecretNorTheUserTokenIsLogged(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	w.fake.Set(func(f *fakeGitHub) { f.revokeFails = true })
	res := w.bindWith(t, fakeInstallID, fakeInstall{Login: "acme", AccountID: 77, Type: "Organization"}, map[string]fakeMember{"acme": {State: "active", Role: "admin"}}, func(*fakeGitHub) {})
	require.Equal(t, http.StatusCreated, res.Status, string(res.Raw))
	logs := w.env.Logs.String()
	assert.Contains(t, logs, "could not be revoked")
	for _, secret := range []string{w.fake.clientSecret, w.fake.webhookSecret, "user-rv" + strconv.FormatInt(fakeInstallID, 10), "good-code"} {
		assert.NotContains(t, logs, secret)
		assert.NotContains(t, string(res.Raw), secret)
	}
}

func TestTheCachedAPITokenIsDroppedWhenAConnectionIsRevokedAndWhenGitHubDeletesTheInstallation(t *testing.T) {
	w := newGitHubWorld(t)
	c, _ := w.ready(t)
	mints := func() int { return len(w.fake.Calls(http.MethodPost, "/app/installations/")) }
	list := func(id string) {
		res := w.owner.Get(w.connectionsPath("/" + id + "/repositories"))
		require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	}
	list(c.Id)
	cached := mints()
	list(c.Id)
	require.Equal(t, cached, mints())

	revoke := w.owner.Do(apptest.Request{Method: http.MethodPost, Path: w.connectionsPath("/" + c.Id + "/revoke")})
	require.Equal(t, http.StatusOK, revoke.Status, string(revoke.Raw))
	again := w.connect(t, "again")
	list(again.Id)
	assert.Equal(t, cached+1, mints(), "a revoked connection leaves no cached token")

	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Deleted = true })
	require.Equal(t, http.StatusAccepted, w.deliver("installation", "del-1", repoEnvelope(map[string]any{"action": "deleted"})).Status)
	w.fake.Set(func(f *fakeGitHub) { f.installs[fakeInstallID].Deleted = false })
	last := w.connect(t, "last")
	before := mints()
	list(last.Id)
	assert.Equal(t, before+1, mints(), "a deleted installation leaves no cached token")
}

func TestARepositoryBeyondTheFirstFiveHundredIsLinkedAndTheListSaysItIsCut(t *testing.T) {
	w := newGitHubWorld(t)
	w.fake.Set(func(f *fakeGitHub) { f.extraRepos = 600 })
	w.createApp(t)
	c := w.connect(t, "c1")
	r := w.linkRepo(t, c)
	assert.Equal(t, fakeRepoName, r.FullName)

	res := w.owner.Get(w.connectionsPath("/" + c.Id + "/repositories"))
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	var got struct {
		Repositories []struct{ ExternalId string }
		Truncated    bool
	}
	res.Decode(t, &got)
	assert.Len(t, got.Repositories, 500)
	assert.True(t, got.Truncated)

	small := newGitHubWorld(t)
	small.createApp(t)
	sc := small.connect(t, "c1")
	list := small.owner.Get(small.connectionsPath("/" + sc.Id + "/repositories"))
	var one struct {
		Repositories []struct{ ExternalId string }
		Truncated    bool
	}
	list.Decode(t, &one)
	assert.Len(t, one.Repositories, 1)
	assert.False(t, one.Truncated)
}

func TestAnInstallationTooBigToSearchFailsClosedWithAClearCode(t *testing.T) {
	w := newGitHubWorld(t)
	w.fake.Set(func(f *fakeGitHub) { f.extraRepos = 10050 })
	w.createApp(t)
	c := w.connect(t, "c1")
	res := w.owner.Do(putRequest(w.repoPath(), map[string]any{"ConnectionId": c.Id, "ExternalId": strconv.FormatInt(fakeRepoID, 10)}))
	requireError(t, res, http.StatusConflict, "GITHUB_REPOSITORIES_TOO_MANY")
	assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "Repositories"`))
}

func TestRefsPullRequestsAndCheckRunsFollowARenameByIdAndNeverTouchTheOldName(t *testing.T) {
	w := newGitHubWorld(t)
	_, r := w.ready(t)
	repoID := uuid.MustParse(r.Id)
	w.fake.Set(func(f *fakeGitHub) {
		f.repoName = "acme/renamed"
		f.pulls[7] = w.pull(7, headAfter, fakeRepoID)
	})

	require.Equal(t, http.StatusAccepted, w.deliver("push", "rn-1", pushBody("refs/heads/main", sha)).Status)
	pr := repoEnvelope(map[string]any{"action": "opened", "number": 7, "pull_request": map[string]any{"head": map[string]any{"sha": headAfter}}})
	require.Equal(t, http.StatusAccepted, w.deliver("pull_request", "rn-2", pr).Status)
	require.Len(t, w.triggers.Received(), 2)

	svc := w.env.Wired.Sources
	require.NoError(t, svc.RecordStatus(t.Context(), sqlc.New(w.env.Pool), sources.DesiredStatus{
		OrganizationID: w.org, RepositoryID: repoID, RunID: uuid.New(), Sha: sha, State: sources.StatusRunning,
	}))
	pass, err := svc.SendStatuses(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, pass.Sent)
	assert.Len(t, w.fake.Runs(), 1)
	assert.Empty(t, w.fake.Calls(http.MethodGet, "/repos/acme/shop/"))
	assert.Empty(t, w.fake.Calls(http.MethodPost, "/repos/acme/shop/"))
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "Repositories" WHERE "FullName" = 'acme/renamed'`))
}

func TestARepositoryRemovedFromTheInstallationIsNeitherReadNorReportedNorRunEvenWhenPublic(t *testing.T) {
	w := newGitHubWorld(t)
	_, r := w.ready(t)
	repoID := uuid.MustParse(r.Id)
	w.fake.Set(func(f *fakeGitHub) {
		f.repoIDs = nil
		f.files[".dhow/pipeline.yml@"+sha] = "version: 1\n"
		f.pulls[7] = w.pull(7, headAfter, fakeRepoID)
	})
	reads := len(w.fake.Calls(http.MethodGet, "/repos/"))

	body, found, err := w.env.Wired.Sources.FetchDefinition(t.Context(), w.org, repoID, sha, ".dhow/pipeline.yml")
	require.ErrorIs(t, err, sources.ErrRepositoryNotInInstallation)
	assert.False(t, found)
	assert.Empty(t, body)

	push := w.deliver("push", "gone-1", pushBody("refs/heads/main", sha))
	require.Equal(t, http.StatusAccepted, push.Status, string(push.Raw))
	pr := repoEnvelope(map[string]any{"action": "opened", "number": 7, "pull_request": map[string]any{"head": map[string]any{"sha": headAfter}}})
	require.Equal(t, http.StatusAccepted, w.deliver("pull_request", "gone-2", pr).Status)
	assert.Empty(t, w.triggers.Received())
	assert.Equal(t, "repository_not_linked", w.reasons(t)["gone-1"])
	assert.Equal(t, "repository_not_linked", w.reasons(t)["gone-2"])

	require.NoError(t, w.env.Wired.Sources.RecordStatus(t.Context(), sqlc.New(w.env.Pool), sources.DesiredStatus{
		OrganizationID: w.org, RepositoryID: repoID, RunID: uuid.New(), Sha: sha, State: sources.StatusRunning,
	}))
	pass, err := w.env.Wired.Sources.SendStatuses(t.Context())
	require.NoError(t, err)
	assert.Zero(t, pass.Sent)
	assert.Empty(t, w.fake.Runs())
	assert.Equal(t, reads, len(w.fake.Calls(http.MethodGet, "/repos/")), "nothing is read from a repository outside the installation")
}

func TestTheSetupFlowLimitIsPerUserSoAnotherUserIsNotLimited(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	for range 25 {
		w.owner.Do(apptest.Request{Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/git-connections/github/install")})
	}
	limited := w.owner.Do(apptest.Request{Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/git-connections/github/install")})
	require.Equal(t, http.StatusTooManyRequests, limited.Status, string(limited.Raw))

	w.env.SeedUser(w.org, "second@example.com", "a long unusual passphrase 94", "owner")
	second, login := w.env.Login("second@example.com", "a long unusual passphrase 94")
	require.Equal(t, http.StatusOK, login.Status, string(login.Raw))
	free := second.Do(apptest.Request{Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/git-connections/github/install")})
	assert.Equal(t, http.StatusOK, free.Status, string(free.Raw))
}
