package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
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

const (
	envGitLabURL     = "DHOW_GITLAB_URL"
	envGitLabAccess  = "DHOW_GITLAB_TOKEN"
	envGitLabProject = "DHOW_GITLAB_TEST_PROJECT"
	hookStandIn      = "https://example.com/dhow-provider-test"
)

type realGitLab struct {
	t        *testing.T
	upstream *url.URL
	pat      string
	project  string
	mu       sync.Mutex
	hookTok  string
}

func (r *realGitLab) hookToken() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hookTok
}

func (r *realGitLab) api(method, path string, body any, out any) int {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(r.t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, r.upstream.String()+"/api/v4"+path, reader)
	require.NoError(r.t, err)
	req.Header.Set("Authorization", "Bearer "+r.pat)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	require.NoError(r.t, err)
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func (r *realGitLab) ref() string { return url.PathEscape(r.project) }

func (r *realGitLab) handler(sshPort string) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(r.upstream)
			pr.Out.Host = r.upstream.Host
			pr.Out.Header.Del("Accept-Encoding")
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.Request.Method != http.MethodGet || !strings.HasSuffix(resp.Request.URL.EscapedPath(), "/projects/"+r.ref()) {
				return nil
			}
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				return err
			}
			var view map[string]any
			if json.Unmarshal(raw, &view) == nil {
				view["ssh_url_to_repo"] = "ssh://git@" + gitlabHost + ":" + sshPort + "/" + r.project + ".git"
				raw, _ = json.Marshal(view)
			}
			resp.Body = io.NopCloser(bytes.NewReader(raw))
			resp.ContentLength, resp.Header["Content-Length"] = int64(len(raw)), nil
			return nil
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path := req.URL.EscapedPath()
		switch {
		case req.Method == http.MethodPost && path == "/oauth/token":
			reply(w, http.StatusOK, map[string]string{"access_token": r.pat})
		case req.Method == http.MethodGet && path == "/oauth/token/info":
			reply(w, http.StatusOK, map[string]any{"scope": []string{"api"}, "application": map[string]string{"uid": gitlabClient}})
		case req.Method == http.MethodPost && path == "/oauth/revoke":
			reply(w, http.StatusOK, map[string]string{})
		case req.Method == http.MethodPost && strings.HasSuffix(path, "/hooks"):
			raw, _ := io.ReadAll(req.Body)
			var body map[string]any
			if json.Unmarshal(raw, &body) == nil {
				r.mu.Lock()
				r.hookTok, _ = body["token"].(string)
				r.mu.Unlock()
				body["url"] = hookStandIn
				raw, _ = json.Marshal(body)
			}
			req.Body, req.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
			proxy.ServeHTTP(w, req)
		default:
			proxy.ServeHTTP(w, req)
		}
	})
}

func (r *realGitLab) cleanup() {
	var hooks []struct {
		ID  int
		URL string
	}
	r.api(http.MethodGet, "/projects/"+r.ref()+"/hooks", nil, &hooks)
	for _, h := range hooks {
		if h.URL == hookStandIn {
			r.api(http.MethodDelete, "/projects/"+r.ref()+"/hooks/"+itoa(h.ID), nil, nil)
		}
	}
	var keys []struct {
		ID    int
		Title string
	}
	r.api(http.MethodGet, "/projects/"+r.ref()+"/deploy_keys", nil, &keys)
	for _, k := range keys {
		if strings.HasPrefix(k.Title, "Dhow") {
			r.api(http.MethodDelete, "/projects/"+r.ref()+"/deploy_keys/"+itoa(k.ID), nil, nil)
		}
	}
	var tokens []struct {
		ID   int
		Name string
	}
	r.api(http.MethodGet, "/projects/"+r.ref()+"/access_tokens", nil, &tokens)
	for _, tk := range tokens {
		if tk.Name == "dhow" {
			r.api(http.MethodDelete, "/projects/"+r.ref()+"/access_tokens/"+itoa(tk.ID), nil, nil)
		}
	}
}

func itoa(v int) string { return strconv.Itoa(v) }

func (r *realGitLab) statusDiagnosis(t *testing.T, g gitlabWorld, head string) string {
	t.Helper()
	var lastError, token string
	require.NoError(t, g.env.Pool.QueryRow(context.Background(), `SELECT coalesce(c."LastError", ''),
		CASE WHEN r."ApiTokenLostAt" IS NOT NULL THEN 'lost' WHEN r."ApiTokenSealed" IS NOT NULL THEN 'present' ELSE 'none' END
		FROM "CommitStatusReports" c JOIN "Repositories" r ON r."Id" = c."RepositoryId"`).Scan(&lastError, &token))
	var answer json.RawMessage
	code := r.api(http.MethodPost, "/projects/"+r.ref()+"/statuses/"+head,
		map[string]string{"state": "success", "name": "dhow-diagnosis", "target_url": apptest.PublicOrigin + "/runs/1"}, &answer)
	if code < http.StatusMultipleChoices {
		answer = nil
	}
	return "project token " + token + ", last error " + strconv.Quote(lastError) +
		", the same status with the setup token answered " + itoa(code) + " " + string(answer)
}

func TestARealGitLabAcceptsTheSetupTheHeadCheckAndTheStatuses(t *testing.T) {
	upstream, token, project := os.Getenv(envGitLabURL), os.Getenv(envGitLabAccess), os.Getenv(envGitLabProject)
	if upstream == "" || token == "" || project == "" {
		t.Skip("DHOW_GITLAB_URL, DHOW_GITLAB_TOKEN and DHOW_GITLAB_TEST_PROJECT select a real GitLab; they are not set")
	}
	u, err := url.Parse(upstream)
	require.NoError(t, err)
	remote := &realGitLab{t: t, upstream: u, pat: token, project: project}
	t.Cleanup(remote.cleanup)

	g := newGitLabWorld(t)
	g.fake.srv.Config.Handler = remote.handler(g.ssh.port)
	g.register(t)

	var view struct {
		ID            int
		DefaultBranch string `json:"default_branch"`
	}
	require.Equal(t, http.StatusOK, remote.api(http.MethodGet, "/projects/"+remote.ref(), nil, &view))
	var branch struct{ Commit struct{ ID string } }
	require.Equal(t, http.StatusOK, remote.api(http.MethodGet, "/projects/"+remote.ref()+"/repository/branches/"+url.PathEscape(view.DefaultBranch), nil, &branch))
	head := branch.Commit.ID
	require.NotEmpty(t, head)

	started := g.start(g.owner, g.fake.base(), project)
	require.Equal(t, http.StatusOK, started.Status, string(started.Raw))
	var flow startedFlow
	started.Decode(t, &flow)
	res := g.callback(g.owner, flow.query(t).Get("state"), "code-from-the-stand-in")
	require.Equal(t, http.StatusCreated, res.Status, string(res.Raw))
	var r repoView
	res.Decode(t, &r)
	assert.Equal(t, "gitlab", r.Provider)

	var hooks []struct{ URL string }
	remote.api(http.MethodGet, "/projects/"+remote.ref()+"/hooks", nil, &hooks)
	assert.NotEmpty(t, hooks, "the webhook exists at GitLab")
	var keys []struct {
		Title   string
		CanPush bool `json:"can_push"`
	}
	remote.api(http.MethodGet, "/projects/"+remote.ref()+"/deploy_keys", nil, &keys)
	found := false
	for _, k := range keys {
		if strings.HasPrefix(k.Title, "Dhow") {
			found = true
			assert.False(t, k.CanPush, "the deploy key is read-only at GitLab")
		}
	}
	assert.True(t, found, "the deploy key exists at GitLab")

	require.Equal(t, http.StatusOK, g.post(g.owner, "confirm-host-key", map[string]string{"Fingerprint": g.ssh.fingerprint}).Status)
	c := connectedRepo{gitlabWorld: g, repo: r, secret: remote.hookToken()}
	require.NotEmpty(t, c.secret)

	ok := c.push(c.secret, uuid.NewString(), "refs/heads/"+view.DefaultBranch, head)
	require.Equal(t, http.StatusAccepted, ok.Status, string(ok.Raw))
	require.Len(t, c.triggers.Received(), 1, "the real head of the branch triggers a run")
	old := c.push(c.secret, uuid.NewString(), "refs/heads/"+view.DefaultBranch, otherSha)
	require.Equal(t, http.StatusAccepted, old.Status, string(old.Raw))
	assert.Len(t, c.triggers.Received(), 1, "a sha that is not the head is superseded")

	require.NoError(t, dbtx.Run(context.Background(), g.env.Pool, func(q *sqlc.Queries) error {
		return g.env.Wired.Sources.RecordStatus(context.Background(), q, sources.DesiredStatus{
			OrganizationID: g.org, RepositoryID: uuid.MustParse(r.Id), RunID: uuid.New(), Sha: head, State: sources.StatusSuccess,
			TargetURL: apptest.PublicOrigin + "/runs/1",
		})
	}))
	pass, err := g.env.Wired.Sources.SendStatuses(context.Background())
	require.NoError(t, err)
	if !assert.Equal(t, 1, pass.Sent+pass.Refused, "%+v", pass) || pass.Refused == 1 {
		t.Log(remote.statusDiagnosis(t, g, head))
	}
	if pass.Refused == 1 {
		assert.Equal(t, "gitlab_status_refused", c.state(t))
	}
	var statuses []struct{ Name, Status string }
	remote.api(http.MethodGet, "/projects/"+remote.ref()+"/repository/commits/"+head+"/statuses", nil, &statuses)
	seen := false
	for _, s := range statuses {
		seen = seen || (s.Name == "dhow" && s.Status == "success")
	}
	if pass.Sent == 1 {
		assert.True(t, seen, "the commit status is visible at GitLab")
	}

	_, err = g.env.Pool.Exec(context.Background(), `UPDATE "Repositories" SET "ApiTokenExpiresAt" = $1`, g.env.Clock.Now().Add(5*24*time.Hour))
	require.NoError(t, err)
	renewal, err := g.env.Wired.Sources.RenewGitLabTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, renewal.Renewed, "the project token rotates itself at GitLab")
	g.requireAbsent(t, "the personal token", token)
}
