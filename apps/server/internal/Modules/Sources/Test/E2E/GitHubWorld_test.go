package e2e_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/netguard"
)

const (
	instanceGitHub = "/instance/git-providers/github"
	githubAddress  = "10.255.0.20"
)

type ghWorld struct {
	env      *apptest.Env
	owner    *apptest.Client
	org      uuid.UUID
	project  uuid.UUID
	fake     *fakeGitHub
	triggers *apptest.FakeTriggers
}

func newGitHubWorld(t *testing.T) ghWorld {
	t.Helper()
	return newGitHubWorldAt(t, githubAddress)
}

func newGitHubWorldAt(t *testing.T, address string) ghWorld {
	t.Helper()
	fake := newFakeGitHub(t)
	triggers := &apptest.FakeTriggers{}
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "api.github.com" || host == "github.com" {
			return []netip.Addr{netip.MustParseAddr(address)}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	env := apptest.NewWithOptions(t, apptest.Options{
		Triggers: triggers, GitLookup: lookup, GitDial: fake.Dial, GitHubTLS: fake.TLS(),
		Profile: func(c *config.Config) {
			allowed, err := netguard.ParseCIDRs("10.255.0.0/16")
			require.NoError(t, err)
			c.Sources.AllowPrivate = allowed
		},
	})
	owner, d := env.SetupAndLogin()
	org := env.OrganizationID(d.OrgSlug)
	return ghWorld{env: env, owner: owner, org: org, project: env.SeedProject(org, uuid.MustParse(owner.UserID)), fake: fake, triggers: triggers}
}

type appView struct {
	Configured bool
	AppId      *int64
	Slug       *string
	InstallUrl *string
	WebhookUrl string
}

type manifestView struct {
	PostUrl  string
	Manifest string
}

type connectionView struct {
	Id, Provider, State string
	AccountLogin        *string
	InstallationId      *int64
}

func stateOf(t *testing.T, address string) string {
	t.Helper()
	u, err := url.Parse(address)
	require.NoError(t, err)
	state := u.Query().Get("state")
	require.NotEmpty(t, state)
	return state
}

func (w ghWorld) startManifest(t *testing.T) (apptest.Response, manifestView) {
	t.Helper()
	res := w.owner.Do(apptest.Request{Method: http.MethodPost, Path: instanceGitHub + "/manifest", Body: map[string]any{"Name": "dhow-test"}})
	var m manifestView
	if res.Status == http.StatusOK {
		res.Decode(t, &m)
	}
	return res, m
}

func (w ghWorld) finishManifest(c *apptest.Client, code, state string) apptest.Response {
	return c.Do(apptest.Request{Method: http.MethodPost, Path: instanceGitHub + "/manifest-callback", Body: map[string]any{"Code": code, "State": state}})
}

func (w ghWorld) createApp(t *testing.T) appView {
	t.Helper()
	res, m := w.startManifest(t)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	done := w.finishManifest(w.owner, "good-code", stateOf(t, m.PostUrl))
	require.Equal(t, http.StatusOK, done.Status, string(done.Raw))
	var a appView
	done.Decode(t, &a)
	return a
}

func (w ghWorld) connectionsPath(rest string) string {
	return apptest.OrgPath(w.org, "/git-connections"+rest)
}

func (w ghWorld) startInstall(t *testing.T, c *apptest.Client, org uuid.UUID) string {
	t.Helper()
	res := c.Do(apptest.Request{Method: http.MethodPost, Path: apptest.OrgPath(org, "/git-connections/github/install")})
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	var in struct{ InstallUrl string }
	res.Decode(t, &in)
	return stateOf(t, in.InstallUrl)
}

func (w ghWorld) finishInstall(c *apptest.Client, org uuid.UUID, installation int64, code, state string) apptest.Response {
	return c.Do(apptest.Request{
		Method: http.MethodPost, Path: apptest.OrgPath(org, "/git-connections/github/install-callback"),
		Body: map[string]any{"InstallationId": installation, "Code": code, "State": state},
	})
}

func (w ghWorld) grant(code string, installations ...int64) {
	w.fake.Set(func(f *fakeGitHub) {
		token := "user-" + code
		f.userGrants[token] = installations
		f.userIDs[token] = 1000
		f.members[token] = map[string]fakeMember{}
		for _, id := range installations {
			if in := f.installs[id]; in != nil {
				f.members[token][strings.ToLower(in.Login)] = fakeMember{State: "active", Role: "admin"}
			}
		}
	})
}

func (w ghWorld) connect(t *testing.T, code string) connectionView {
	t.Helper()
	w.grant(code, fakeInstallID)
	res := w.finishInstall(w.owner, w.org, fakeInstallID, code, w.startInstall(t, w.owner, w.org))
	require.Equal(t, http.StatusCreated, res.Status, string(res.Raw))
	var c connectionView
	res.Decode(t, &c)
	return c
}

func (w ghWorld) repoPath() string {
	return apptest.OrgPath(w.org, "/projects/"+w.project.String()+"/repository")
}

func (w ghWorld) linkRepo(t *testing.T, c connectionView) repoView {
	t.Helper()
	res := w.owner.Do(apptest.Request{Method: http.MethodPut, Path: w.repoPath(), Body: map[string]any{
		"ConnectionId": c.Id, "ExternalId": strconv.FormatInt(fakeRepoID, 10),
	}})
	return linked(t, res, http.StatusCreated).Repository
}

func (w ghWorld) ready(t *testing.T) (connectionView, repoView) {
	t.Helper()
	w.createApp(t)
	c := w.connect(t, "ready")
	return c, w.linkRepo(t, c)
}

func (w ghWorld) sign(body []byte) string {
	h := hmac.New(sha256.New, []byte(w.fake.webhookSecret))
	h.Write(body)
	return "sha256=" + hex.EncodeToString(h.Sum(nil))
}

func (w ghWorld) deliver(event, delivery string, payload map[string]any) apptest.Response {
	body, err := json.Marshal(payload)
	require.NoError(w.env.T, err)
	return w.deliverRaw(event, delivery, body, w.sign(body))
}

func (w ghWorld) deliverRaw(event, delivery string, body []byte, signature string) apptest.Response {
	return w.env.Webhook(http.MethodPost, "/webhooks/github", map[string]string{
		"X-Hub-Signature-256": signature, "X-GitHub-Delivery": delivery, "X-GitHub-Event": event,
	}, body)
}

func repoEnvelope(extra map[string]any) map[string]any {
	out := map[string]any{
		"installation": map[string]any{"id": fakeInstallID}, "repository": map[string]any{"id": fakeRepoID, "full_name": fakeRepoName},
		"sender": map[string]any{"login": "sara"},
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func (w ghWorld) deliveries(t *testing.T) int {
	t.Helper()
	return w.env.CountRows(`SELECT count(*) FROM "WebhookDeliveries"`)
}

func pushBody(ref, after string) map[string]any {
	return repoEnvelope(map[string]any{"ref": ref, "after": after, "deleted": false, "head_commit": map[string]any{"id": after}})
}
