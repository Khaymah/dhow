package e2e_test

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/netguard"
)

const applicationsPath = "/instance/settings/gitlab-applications"

type gitlabWorld struct {
	world
	fake *fakeGitLab
	ssh  sshServer
}

type startedFlow struct {
	AuthorizeUrl string
	ExpiresAt    string
}

func (s startedFlow) query(t *testing.T) url.Values {
	t.Helper()
	u, err := url.Parse(s.AuthorizeUrl)
	require.NoError(t, err)
	return u.Query()
}

func gitlabLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if host == gitlabHost {
		return []netip.Addr{netip.MustParseAddr("10.255.0.10")}, nil
	}
	return lookup(ctx, host)
}

func newGitLabWorld(t *testing.T) gitlabWorld {
	t.Helper()
	ssh := startSSH(t)
	fake := startGitLab(t, ssh)
	triggers := &apptest.FakeTriggers{}
	env := apptest.NewWithOptions(t, apptest.Options{
		Triggers: triggers, GitLookup: gitlabLookup, GitDial: toLoopback, GitLabTLS: fake.tls,
		Profile: func(c *config.Config) {
			allowed, err := netguard.ParseCIDRs("10.255.0.0/16")
			require.NoError(t, err)
			c.Sources.AllowPrivate = allowed
		},
	})
	owner, d := env.SetupAndLogin()
	org := env.OrganizationID(d.OrgSlug)
	w := world{env: env, owner: owner, org: org, project: env.SeedProject(org, uuid.MustParse(owner.UserID)), triggers: triggers}
	return gitlabWorld{world: w, fake: fake, ssh: ssh}
}

func (g gitlabWorld) saveApp(c *apptest.Client, base, secret string) apptest.Response {
	return c.Do(apptest.Request{Method: http.MethodPut, Path: applicationsPath, Body: map[string]any{"BaseUrl": base, "ClientId": gitlabClient, "ClientSecret": secret}})
}

func (g gitlabWorld) register(t *testing.T) {
	t.Helper()
	res := g.saveApp(g.owner, g.fake.base(), g.fake.secret)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
}

func (g gitlabWorld) start(c *apptest.Client, base, project string) apptest.Response {
	return g.post(c, "gitlab/start", map[string]any{"BaseUrl": base, "Project": project})
}

func (g gitlabWorld) started(t *testing.T) startedFlow {
	t.Helper()
	res := g.start(g.owner, g.fake.base(), gitlabRemote)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	var f startedFlow
	res.Decode(t, &f)
	return f
}

func (g gitlabWorld) callback(c *apptest.Client, state, code string) apptest.Response {
	return g.post(c, "gitlab/callback", map[string]any{"State": state, "Code": code})
}

func (g gitlabWorld) authorize(t *testing.T) (state, code string) {
	t.Helper()
	q := g.started(t).query(t)
	assert.Equal(t, gitlabClient, q.Get("client_id"))
	assert.Equal(t, redirectURI, q.Get("redirect_uri"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.Equal(t, "api", q.Get("scope"))
	return q.Get("state"), g.fake.issueCode(q.Get("code_challenge"))
}

func (g gitlabWorld) connect(t *testing.T) repoView {
	t.Helper()
	state, code := g.authorize(t)
	res := g.callback(g.owner, state, code)
	require.Equal(t, http.StatusCreated, res.Status, string(res.Raw))
	var r repoView
	res.Decode(t, &r)
	return r
}

func (g gitlabWorld) text(t *testing.T) string {
	t.Helper()
	rows, err := g.env.Pool.Query(t.Context(), `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`)
	require.NoError(t, err)
	var tables []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		tables = append(tables, name)
	}
	rows.Close()
	var b strings.Builder
	for _, table := range tables {
		var dump string
		require.NoError(t, g.env.Pool.QueryRow(t.Context(),
			`SELECT coalesce(string_agg(x::text, E'\n'), '') FROM "`+table+`" AS x`).Scan(&dump))
		b.WriteString(dump)
	}
	b.WriteString(g.env.Logs.String())
	return b.String()
}

func (g gitlabWorld) requireAbsent(t *testing.T, label string, values ...string) {
	t.Helper()
	all := g.text(t)
	for _, v := range values {
		require.NotEmpty(t, v, label)
		assert.NotContains(t, all, v, "%s must not be stored or logged", label)
	}
}
