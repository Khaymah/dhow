package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/netguard"
)

var (
	ErrGitHubNotFound      = errors.New("github: the object does not exist or is not visible to this token")
	ErrGitHubDenied        = errors.New("github: the request was refused")
	ErrGitHubRejected      = errors.New("github: the request was not valid")
	ErrGitHubUnavailable   = errors.New("github: the server failed or did not answer")
	ErrGitHubResponse      = errors.New("github: the answer cannot be used")
	ErrMembersPermission   = errors.New("github: the user token cannot read organization memberships")
	ErrRepositoriesTooMany = errors.New("github: the installation has more repositories than can be searched")
)

var (
	fullNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100}$`)
	codePattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	loginPattern    = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
)

type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return "github: the rate limit is reached, retry after " + e.RetryAfter.String()
}

type githubAPI struct {
	api    string
	web    string
	client *http.Client
	now    func() time.Time
}

type apiRequest struct {
	method  string
	url     string
	bearer  string
	basicID string
	basicPW string
	accept  string
	body    any
	limit   int64
}

const (
	acceptJSON = "application/vnd.github+json"
	acceptRaw  = "application/vnd.github.raw+json"
)

func fullNameOK(v string) bool {
	if !fullNamePattern.MatchString(v) {
		return false
	}
	for _, part := range strings.Split(v, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

func scrub(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func (g *githubAPI) send(ctx context.Context, r apiRequest) ([]byte, error) {
	var body io.Reader
	if r.body != nil {
		raw, err := json.Marshal(r.body)
		if err != nil {
			return nil, fmt.Errorf("encode the request: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, body)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGitHubRejected, scrub(err))
	}
	accept := r.accept
	if accept == "" {
		accept = acceptJSON
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", config.GitHubAPIVersion)
	req.Header.Set("User-Agent", config.GitHubUserAgent)
	if r.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+r.bearer)
	}
	if r.basicID != "" {
		req.SetBasicAuth(r.basicID, r.basicPW)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGitHubUnavailable, scrub(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.CopyN(io.Discard, resp.Body, config.WebhookDrainBytes)
		return nil, g.statusError(resp)
	}
	if r.limit > 0 {
		return io.ReadAll(io.LimitReader(resp.Body, r.limit))
	}
	out, err := netguard.ReadLimited(resp.Body, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGitHubResponse, err)
	}
	return out, nil
}

func (g *githubAPI) statusError(resp *http.Response) error {
	status := resp.StatusCode
	if wait, limited := g.rateLimit(resp); limited {
		return &RateLimitedError{RetryAfter: wait}
	}
	switch {
	case status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusGone:
		return fmt.Errorf("%w: status %d", ErrGitHubNotFound, status)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%w: status %d", ErrGitHubDenied, status)
	case status >= http.StatusInternalServerError:
		return fmt.Errorf("%w: status %d", ErrGitHubUnavailable, status)
	default:
		return fmt.Errorf("%w: status %d", ErrGitHubRejected, status)
	}
}

func (g *githubAPI) rateLimit(resp *http.Response) (time.Duration, bool) {
	status := resp.StatusCode
	if status != http.StatusTooManyRequests && status != http.StatusForbidden {
		return 0, false
	}
	remaining := resp.Header.Get("X-RateLimit-Remaining")
	retry := resp.Header.Get("Retry-After")
	if status == http.StatusForbidden && remaining != "0" && retry == "" {
		return 0, false
	}
	wait := config.GitHubRateLimitFallback
	if secs, err := strconv.ParseInt(retry, 10, 64); err == nil && secs > 0 {
		wait = time.Duration(secs) * time.Second
	} else if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		if d := time.Unix(reset, 0).Sub(g.now()); d > 0 {
			wait = d
		}
	}
	return min(wait, config.GitHubRetryAfterMax), true
}

func (g *githubAPI) getJSON(ctx context.Context, bearer, path string, into any) error {
	raw, err := g.send(ctx, apiRequest{method: http.MethodGet, url: g.api + path, bearer: bearer})
	if err != nil {
		return err
	}
	return decodeAPI(raw, into)
}

func decodeAPI(raw []byte, into any) error {
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%w: %w", ErrGitHubResponse, err)
	}
	return nil
}

type ghManifestApp struct {
	ID            int64  `json:"Id"`
	Slug          string `json:"Slug"`
	ClientID      string `json:"Client_id"`
	ClientSecret  string `json:"Client_secret"`
	WebhookSecret string `json:"Webhook_secret"`
	PEM           string `json:"Pem"`
}

func (g *githubAPI) convertManifest(ctx context.Context, code string) (ghManifestApp, error) {
	if !codePattern.MatchString(code) {
		return ghManifestApp{}, fmt.Errorf("%w: the code has an unexpected shape", ErrGitHubRejected)
	}
	raw, err := g.send(ctx, apiRequest{method: http.MethodPost, url: g.api + "/app-manifests/" + url.PathEscape(code) + "/conversions"})
	if err != nil {
		return ghManifestApp{}, err
	}
	var app ghManifestApp
	if err := decodeAPI(raw, &app); err != nil {
		return ghManifestApp{}, err
	}
	if app.ID <= 0 || app.Slug == "" || app.ClientID == "" || app.ClientSecret == "" || app.WebhookSecret == "" || app.PEM == "" {
		return ghManifestApp{}, fmt.Errorf("%w: the App is incomplete", ErrGitHubResponse)
	}
	return app, nil
}

type ghAccount struct {
	ID    int64  `json:"Id"`
	Login string `json:"Login"`
	Type  string `json:"Type"`
}

type ghInstallation struct {
	ID          int64     `json:"Id"`
	Account     ghAccount `json:"Account"`
	SuspendedAt *string   `json:"Suspended_at"`
}

func (g *githubAPI) userToken(ctx context.Context, clientID, clientSecret, code string) (string, error) {
	if !codePattern.MatchString(code) {
		return "", fmt.Errorf("%w: the code has an unexpected shape", ErrGitHubRejected)
	}
	raw, err := g.send(ctx, apiRequest{
		method: http.MethodPost, url: g.web + "/login/oauth/access_token", accept: "application/json",
		body: map[string]string{"client_id": clientID, "client_secret": clientSecret, "code": code},
	})
	if err != nil {
		return "", err
	}
	var out struct {
		AccessToken string `json:"Access_token"`
		Error       string `json:"Error"`
	}
	if err := decodeAPI(raw, &out); err != nil {
		return "", err
	}
	if out.Error != "" || out.AccessToken == "" {
		return "", fmt.Errorf("%w: the code was not accepted", ErrGitHubDenied)
	}
	return out.AccessToken, nil
}

func (g *githubAPI) hasUserInstallation(ctx context.Context, userToken string, installation int64) (ghInstallation, bool, error) {
	for page := 1; page <= config.GitHubPagesMax; page++ {
		var out struct {
			Installations []ghInstallation `json:"Installations"`
		}
		path := "/user/installations?per_page=" + strconv.Itoa(config.GitHubPageSize) + "&page=" + strconv.Itoa(page)
		if err := g.getJSON(ctx, userToken, path, &out); err != nil {
			return ghInstallation{}, false, err
		}
		for _, in := range out.Installations {
			if in.ID == installation {
				return in, true, nil
			}
		}
		if len(out.Installations) < config.GitHubPageSize {
			break
		}
	}
	return ghInstallation{}, false, nil
}

func (g *githubAPI) authenticatedUser(ctx context.Context, userToken string) (int64, error) {
	var out struct {
		ID int64 `json:"Id"`
	}
	if err := g.getJSON(ctx, userToken, "/user", &out); err != nil {
		return 0, err
	}
	if out.ID <= 0 {
		return 0, fmt.Errorf("%w: the user has no id", ErrGitHubResponse)
	}
	return out.ID, nil
}

func (g *githubAPI) administersOrganization(ctx context.Context, userToken, login string) (bool, error) {
	if !loginPattern.MatchString(login) {
		return false, nil
	}
	var out struct {
		State string `json:"State"`
		Role  string `json:"Role"`
	}
	err := g.getJSON(ctx, userToken, "/user/memberships/orgs/"+url.PathEscape(login), &out)
	if errors.Is(err, ErrGitHubDenied) {
		return false, ErrMembersPermission
	}
	if errors.Is(err, ErrGitHubNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return out.State == "active" && out.Role == "admin", nil
}

func (g *githubAPI) revokeUserToken(ctx context.Context, clientID, clientSecret, token string) error {
	_, err := g.send(ctx, apiRequest{
		method: http.MethodDelete, url: g.api + "/applications/" + url.PathEscape(clientID) + "/token",
		basicID: clientID, basicPW: clientSecret, body: map[string]string{"access_token": token},
	})
	return err
}

func (g *githubAPI) installation(ctx context.Context, appJWT string, id int64) (ghInstallation, error) {
	var out ghInstallation
	err := g.getJSON(ctx, appJWT, "/app/installations/"+strconv.FormatInt(id, 10), &out)
	return out, err
}

func scopeBody(repository int64, permissions map[string]string) map[string]any {
	return map[string]any{"repository_ids": []int64{repository}, "permissions": permissions}
}

type ghToken struct {
	Token        string            `json:"Token"`
	ExpiresAt    time.Time         `json:"Expires_at"`
	Permissions  map[string]string `json:"Permissions"`
	Repositories []struct {
		ID int64 `json:"Id"`
	} `json:"Repositories"`
}

func (g *githubAPI) installationToken(ctx context.Context, appJWT string, installation int64, scope map[string]any) (ghToken, error) {
	r := apiRequest{
		method: http.MethodPost, bearer: appJWT,
		url: g.api + "/app/installations/" + strconv.FormatInt(installation, 10) + "/access_tokens",
	}
	if scope != nil {
		r.body = scope
	}
	raw, err := g.send(ctx, r)
	if err != nil {
		return ghToken{}, err
	}
	var out ghToken
	if err := decodeAPI(raw, &out); err != nil {
		return ghToken{}, err
	}
	if out.Token == "" || out.ExpiresAt.IsZero() {
		return ghToken{}, fmt.Errorf("%w: the token is incomplete", ErrGitHubResponse)
	}
	return out, nil
}

type ghRepository struct {
	ID            int64  `json:"Id"`
	FullName      string `json:"Full_name"`
	DefaultBranch string `json:"Default_branch"`
	Private       bool   `json:"Private"`
}

func (r ghRepository) valid() bool {
	return r.ID > 0 && fullNameOK(r.FullName) && r.DefaultBranch != ""
}

func (g *githubAPI) repository(ctx context.Context, token string, id int64) (ghRepository, error) {
	var out ghRepository
	if err := g.getJSON(ctx, token, "/repositories/"+strconv.FormatInt(id, 10), &out); err != nil {
		return ghRepository{}, err
	}
	if out.ID != id || !out.valid() {
		return ghRepository{}, fmt.Errorf("%w: the repository is not the one asked for", ErrGitHubResponse)
	}
	return out, nil
}

type ghRepositoryPage struct {
	Total        int            `json:"Total_count"`
	Repositories []ghRepository `json:"Repositories"`
}

func (g *githubAPI) repositoriesPage(ctx context.Context, token string, page int) (ghRepositoryPage, error) {
	var out ghRepositoryPage
	path := "/installation/repositories?per_page=" + strconv.Itoa(config.GitHubPageSize) + "&page=" + strconv.Itoa(page)
	err := g.getJSON(ctx, token, path, &out)
	return out, err
}

func (g *githubAPI) installationRepositories(ctx context.Context, token string) ([]ghRepository, bool, error) {
	var all []ghRepository
	total := 0
	for page := 1; page <= config.GitHubPagesMax && len(all) < config.GitHubRepositoriesMax; page++ {
		out, err := g.repositoriesPage(ctx, token, page)
		if err != nil {
			return nil, false, err
		}
		total = out.Total
		for _, r := range out.Repositories {
			if r.valid() && len(all) < config.GitHubRepositoriesMax {
				all = append(all, r)
			}
		}
		if len(out.Repositories) < config.GitHubPageSize {
			break
		}
	}
	return all, total > len(all), nil
}

func (g *githubAPI) findInstallationRepository(ctx context.Context, token string, id int64) (ghRepository, bool, error) {
	for page := 1; page <= config.GitHubSearchPagesMax; page++ {
		out, err := g.repositoriesPage(ctx, token, page)
		if err != nil {
			return ghRepository{}, false, err
		}
		for _, r := range out.Repositories {
			if r.ID == id && r.valid() {
				return r, true, nil
			}
		}
		if len(out.Repositories) < config.GitHubPageSize {
			return ghRepository{}, false, nil
		}
	}
	return ghRepository{}, false, ErrRepositoriesTooMany
}
