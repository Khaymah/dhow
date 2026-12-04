package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/netguard"
)

const (
	gitlabAPIPrefix   = "/api/v4"
	gitlabDefaultWait = time.Minute
	contentForm       = "application/x-www-form-urlencoded"
	contentJSON       = "application/json"
	maxErrorText      = 512
)

var ErrGitLabRateLimited = errors.New("gitlab is rate limiting this server")

type gitlabStatusError struct {
	Status     int
	RetryAfter time.Duration
	Text       string
}

func (e *gitlabStatusError) Error() string { return "gitlab answered " + strconv.Itoa(e.Status) }

func (e *gitlabStatusError) Is(target error) bool {
	return target == ErrGitLabRateLimited && e.Status == http.StatusTooManyRequests
}

type gitlabRequest struct {
	Base   string
	Token  string
	Method string
	Path   string
	Form   url.Values
	Body   map[string]any
}

type gitlabAPI struct {
	http *http.Client
}

func retryAfterOf(h http.Header) time.Duration {
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return min(time.Duration(n)*time.Second, config.GitLabMaxRetryAfter)
		}
	}
	return gitlabDefaultWait
}

func (r gitlabRequest) payload() (io.Reader, string, error) {
	switch {
	case r.Form != nil:
		return strings.NewReader(r.Form.Encode()), contentForm, nil
	case r.Body != nil:
		raw, err := json.Marshal(r.Body)
		if err != nil {
			return nil, "", fmt.Errorf("encode the gitlab request: %w", err)
		}
		return strings.NewReader(string(raw)), contentJSON, nil
	default:
		return nil, "", nil
	}
}

func (g gitlabAPI) do(ctx context.Context, r gitlabRequest, out any) error {
	body, contentType, err := r.payload()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, r.Base+r.Path, body)
	if err != nil {
		return fmt.Errorf("build the gitlab request: %w", err)
	}
	req.Header.Set("Accept", contentJSON)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if r.Token != "" {
		req.Header.Set("Authorization", "Bearer "+r.Token)
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return fmt.Errorf("call gitlab: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := netguard.ReadLimited(resp.Body, config.GitLabMaxResponseBytes)
	if err != nil {
		return fmt.Errorf("read the gitlab answer: %w", err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return &gitlabStatusError{Status: resp.StatusCode, RetryAfter: retryAfterOf(resp.Header), Text: string(raw[:min(len(raw), maxErrorText)])}
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("read the gitlab answer: %w", err)
	}
	return nil
}

func statusOf(err error) int {
	var se *gitlabStatusError
	if errors.As(err, &se) {
		return se.Status
	}
	return 0
}

func transitionRefused(err error) bool {
	var se *gitlabStatusError
	return errors.As(err, &se) && se.Status == http.StatusBadRequest && strings.Contains(se.Text, "Cannot transition")
}

func projectPath(ref string) string {
	return gitlabAPIPrefix + "/projects/" + url.PathEscape(ref)
}

type gitlabToken struct {
	AccessToken string `json:"Access_token"`
}

type gitlabTokenInfo struct {
	Scope       []string `json:"Scope"`
	Scopes      []string `json:"Scopes"`
	Application struct {
		UID string `json:"Uid"`
	} `json:"Application"`
}

func (t gitlabTokenInfo) has(scope string) bool {
	for _, s := range append(append([]string{}, t.Scope...), t.Scopes...) {
		if s == scope {
			return true
		}
	}
	return false
}

type gitlabAccess struct {
	AccessLevel int `json:"Access_level"`
}

type gitlabProject struct {
	ID                int    `json:"Id"`
	PathWithNamespace string `json:"Path_with_namespace"`
	DefaultBranch     string `json:"Default_branch"`
	SSHURL            string `json:"Ssh_url_to_repo"`
	Permissions       struct {
		Project *gitlabAccess `json:"Project_access"`
		Group   *gitlabAccess `json:"Group_access"`
	} `json:"Permissions"`
}

func (p gitlabProject) level() int {
	level := 0
	for _, a := range []*gitlabAccess{p.Permissions.Project, p.Permissions.Group} {
		if a != nil {
			level = max(level, a.AccessLevel)
		}
	}
	return level
}

type gitlabCreated struct {
	ID        int    `json:"Id"`
	Token     string `json:"Token"`
	ExpiresAt string `json:"Expires_at"`
}

type gitlabCommitRef struct {
	Commit struct {
		ID string `json:"Id"`
	} `json:"Commit"`
}

func (g gitlabAPI) exchange(ctx context.Context, base string, form url.Values) (string, error) {
	var out gitlabToken
	err := g.do(ctx, gitlabRequest{Base: base, Method: http.MethodPost, Path: "/oauth/token", Form: form}, &out)
	return out.AccessToken, err
}

func (g gitlabAPI) tokenInfo(ctx context.Context, base, token string) (gitlabTokenInfo, error) {
	var out gitlabTokenInfo
	err := g.do(ctx, gitlabRequest{Base: base, Token: token, Method: http.MethodGet, Path: "/oauth/token/info"}, &out)
	return out, err
}

func (g gitlabAPI) revoke(ctx context.Context, base string, form url.Values) error {
	return g.do(ctx, gitlabRequest{Base: base, Method: http.MethodPost, Path: "/oauth/revoke", Form: form}, nil)
}

func (g gitlabAPI) project(ctx context.Context, base, token, ref string) (gitlabProject, error) {
	var out gitlabProject
	err := g.do(ctx, gitlabRequest{Base: base, Token: token, Method: http.MethodGet, Path: projectPath(ref)}, &out)
	return out, err
}

func (g gitlabAPI) addDeployKey(ctx context.Context, base, token, project, public string) (int, error) {
	var out gitlabCreated
	err := g.do(ctx, gitlabRequest{
		Base: base, Token: token, Method: http.MethodPost, Path: projectPath(project) + "/deploy_keys",
		Body: map[string]any{"title": config.GitLabDeployKeyTitle, "key": public, "can_push": false},
	}, &out)
	return out.ID, err
}

func (g gitlabAPI) addHook(ctx context.Context, base, token, project, hookURL, secret string) (int, error) {
	var out gitlabCreated
	err := g.do(ctx, gitlabRequest{
		Base: base, Token: token, Method: http.MethodPost, Path: projectPath(project) + "/hooks",
		Body: map[string]any{
			"url": hookURL, "token": secret, "push_events": true, "tag_push_events": true, "merge_requests_events": false,
			"enable_ssl_verification": true, "description": config.GitLabHookDescription,
		},
	}, &out)
	return out.ID, err
}

func (g gitlabAPI) removeDeployKey(ctx context.Context, base, token, project string, id int) error {
	return g.do(ctx, gitlabRequest{
		Base: base, Token: token, Method: http.MethodDelete, Path: projectPath(project) + "/deploy_keys/" + strconv.Itoa(id),
	}, nil)
}

func (g gitlabAPI) removeHook(ctx context.Context, base, token, project string, id int) error {
	return g.do(ctx, gitlabRequest{
		Base: base, Token: token, Method: http.MethodDelete, Path: projectPath(project) + "/hooks/" + strconv.Itoa(id),
	}, nil)
}

func (g gitlabAPI) createProjectToken(ctx context.Context, base, token, project string, expires time.Time) (gitlabCreated, error) {
	var out gitlabCreated
	err := g.do(ctx, gitlabRequest{
		Base: base, Token: token, Method: http.MethodPost, Path: projectPath(project) + "/access_tokens",
		Body: map[string]any{
			"name": config.GitLabTokenName, "scopes": []string{config.GitLabRequiredScope},
			"access_level": config.GitLabDeveloperLevel, "expires_at": expires.UTC().Format(time.DateOnly),
		},
	}, &out)
	return out, err
}

func (g gitlabAPI) rotateProjectToken(ctx context.Context, base, token, project string, expires time.Time) (gitlabCreated, error) {
	var out gitlabCreated
	err := g.do(ctx, gitlabRequest{
		Base: base, Token: token, Method: http.MethodPost, Path: projectPath(project) + "/access_tokens/self/rotate",
		Body: map[string]any{"expires_at": expires.UTC().Format(time.DateOnly)},
	}, &out)
	return out, err
}

func (g gitlabAPI) head(ctx context.Context, base, token, project, kind, name string) (string, error) {
	var out gitlabCommitRef
	err := g.do(ctx, gitlabRequest{
		Base: base, Token: token, Method: http.MethodGet, Path: projectPath(project) + "/repository/" + kind + "/" + url.PathEscape(name),
	}, &out)
	return out.Commit.ID, err
}

func (g gitlabAPI) setStatus(ctx context.Context, base, token, project, sha string, body map[string]any) error {
	return g.do(ctx, gitlabRequest{
		Base: base, Token: token, Method: http.MethodPost, Path: projectPath(project) + "/statuses/" + url.PathEscape(sha), Body: body,
	}, nil)
}

func (g gitlabAPI) revokeSelf(ctx context.Context, base, token string) error {
	return g.do(ctx, gitlabRequest{Base: base, Token: token, Method: http.MethodDelete, Path: gitlabAPIPrefix + "/personal_access_tokens/self"}, nil)
}

type gitlabSelfToken struct {
	Revoked bool  `json:"Revoked"`
	Active  *bool `json:"Active"`
}

func (t gitlabSelfToken) gone() bool { return t.Revoked || (t.Active != nil && !*t.Active) }

func (g gitlabAPI) selfToken(ctx context.Context, base, token string) (gitlabSelfToken, error) {
	var out gitlabSelfToken
	err := g.do(ctx, gitlabRequest{Base: base, Token: token, Method: http.MethodGet, Path: gitlabAPIPrefix + "/personal_access_tokens/self"}, &out)
	return out, err
}
