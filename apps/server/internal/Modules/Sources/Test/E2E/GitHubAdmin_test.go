package e2e_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOnlyWhoAdministersTheInstallationTargetCanBindItAndTheUserTokenIsRevoked(t *testing.T) {
	w := newGitHubWorld(t)
	w.createApp(t)
	admin := map[string]fakeMember{"corp": {State: "active", Role: "admin"}}
	cases := []struct {
		name    string
		install fakeInstall
		members map[string]fakeMember
		status  int
	}{
		{"a collaborator with no membership", fakeInstall{Login: "corp", AccountID: 1, Type: "Organization"}, nil, http.StatusForbidden},
		{"a member who is not an admin", fakeInstall{Login: "corp", AccountID: 1, Type: "Organization"}, map[string]fakeMember{"corp": {State: "active", Role: "member"}}, http.StatusForbidden},
		{"a pending admin", fakeInstall{Login: "corp", AccountID: 1, Type: "Organization"}, map[string]fakeMember{"corp": {State: "pending", Role: "admin"}}, http.StatusForbidden},
		{"an organization admin", fakeInstall{Login: "corp", AccountID: 1, Type: "Organization"}, admin, http.StatusCreated},
		{"the owner of a personal account", fakeInstall{Login: "me", AccountID: 1000, Type: "User"}, nil, http.StatusCreated},
		{"another users personal account", fakeInstall{Login: "other", AccountID: 2000, Type: "User"}, nil, http.StatusForbidden},
		{"an unknown account type", fakeInstall{Login: "odd", AccountID: 1000, Type: "Bot"}, nil, http.StatusForbidden},
	}
	for i, c := range cases {
		id := int64(6000 + i)
		code := "admin" + strconv.Itoa(i)
		install := c.install
		w.fake.Set(func(f *fakeGitHub) { f.installs[id] = &install })
		w.grant(code, id)
		members := c.members
		w.fake.Set(func(f *fakeGitHub) { f.members["user-"+code] = members })
		res := w.finishInstall(w.owner, w.org, id, code, w.startInstall(t, w.owner, w.org))
		assert.Equal(t, c.status, res.Status, "%s: %s", c.name, res.Raw)
		if c.status == http.StatusForbidden {
			requireError(t, res, http.StatusForbidden, "GITHUB_INSTALLATION_NOT_YOURS")
			assert.Equal(t, 0, w.env.CountRows(`SELECT count(*) FROM "GitConnections" WHERE "InstallationId" = $1`, id), c.name)
		}
		w.fake.Set(func(f *fakeGitHub) {
			assert.Contains(t, f.revoked, "user-"+code, "the user token is revoked at GitHub whatever the outcome")
		})
	}
	require.Equal(t, 2, w.env.CountRows(`SELECT count(*) FROM "GitConnections"`))
}
