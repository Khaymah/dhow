//go:build providers

package providers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
)

const (
	apiBase    = "https://api.github.com"
	apiVersion = "2022-11-28"
)

func required(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	require.NotEmpty(t, v, "the variable %s must be set for the providers job", name)
	return v
}

func call(t *testing.T, method, path, bearer string, body any, into any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+path, reader)
	require.NoError(t, err)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("User-Agent", "dhow-providers-test")
	req.Header.Set("Authorization", "Bearer "+bearer)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	require.NoError(t, err)
	if into != nil && res.StatusCode < http.StatusMultipleChoices {
		require.NoError(t, json.Unmarshal(raw, into), "status %d", res.StatusCode)
	}
	return res.StatusCode
}

type installationToken struct {
	Token       string            `json:"token"`
	Permissions map[string]string `json:"permissions"`
	Repos       []struct {
		ID int64 `json:"id"`
	} `json:"repositories"`
}

func TestTheAppTokenTheScopedCheckoutTokenAndTheCheckRunWorkAgainstTheRealGitHub(t *testing.T) {
	appID, err := strconv.ParseInt(required(t, "DHOW_GITHUB_APP_ID"), 10, 64)
	require.NoError(t, err)
	repository := required(t, "DHOW_GITHUB_TEST_REPOSITORY")
	require.True(t, strings.Count(repository, "/") == 1, "DHOW_GITHUB_TEST_REPOSITORY is owner/name")
	_ = required(t, "DHOW_GITHUB_FORK_TOKEN")
	key, err := sources.ParsePrivateKey([]byte(required(t, "DHOW_GITHUB_APP_PRIVATE_KEY")))
	require.NoError(t, err)
	jwt, err := sources.SignAppJWT(key, appID, time.Now())
	require.NoError(t, err)

	var install struct {
		ID int64 `json:"id"`
	}
	require.Equal(t, http.StatusOK, call(t, http.MethodGet, "/repos/"+repository+"/installation", jwt, nil, &install))
	require.Positive(t, install.ID)
	mint := fmt.Sprintf("/app/installations/%d/access_tokens", install.ID)

	var wide installationToken
	require.Equal(t, http.StatusCreated, call(t, http.MethodPost, mint, jwt, nil, &wide))
	var repo struct {
		ID            int64  `json:"id"`
		DefaultBranch string `json:"default_branch"`
	}
	require.Equal(t, http.StatusOK, call(t, http.MethodGet, "/repos/"+repository, wide.Token, nil, &repo))
	assert.Equal(t, "write", wide.Permissions["checks"])
	assert.NotContains(t, wide.Permissions, "statuses")

	var scoped installationToken
	body := map[string]any{"repository_ids": []int64{repo.ID}, "permissions": map[string]string{"contents": "read"}}
	require.Equal(t, http.StatusCreated, call(t, http.MethodPost, mint, jwt, body, &scoped))
	assert.Equal(t, "read", scoped.Permissions["contents"])
	for name, level := range scoped.Permissions {
		assert.True(t, name == "contents" || (name == "metadata" && level == "read"), "unexpected permission %s:%s", name, level)
	}
	require.Len(t, scoped.Repos, 1)
	assert.Equal(t, repo.ID, scoped.Repos[0].ID)

	var ref struct {
		Object struct {
			Type string `json:"type"`
			Sha  string `json:"sha"`
		} `json:"object"`
	}
	require.Equal(t, http.StatusOK, call(t, http.MethodGet, "/repos/"+repository+"/git/ref/heads/"+repo.DefaultBranch, scoped.Token, nil, &ref))
	require.Equal(t, "commit", ref.Object.Type)
	head := ref.Object.Sha

	refused := call(t, http.MethodPost, "/repos/"+repository+"/check-runs", scoped.Token, map[string]any{"name": "Dhow", "head_sha": head}, nil)
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, refused, "the checkout token cannot write")

	external := uuid.NewString()
	create := map[string]any{
		"name": "Dhow", "head_sha": head, "external_id": external, "status": "in_progress",
		"output": map[string]string{"title": "Dhow", "summary": "The run is in progress."},
	}
	var created struct {
		ID int64 `json:"id"`
	}
	require.Equal(t, http.StatusCreated, call(t, http.MethodPost, "/repos/"+repository+"/check-runs", wide.Token, create, &created))

	var listed struct {
		CheckRuns []struct {
			ID         int64  `json:"id"`
			ExternalID string `json:"external_id"`
		} `json:"check_runs"`
	}
	list := fmt.Sprintf("/repos/%s/commits/%s/check-runs?check_name=Dhow&app_id=%d&per_page=100", repository, head, appID)
	require.Equal(t, http.StatusOK, call(t, http.MethodGet, list, wide.Token, nil, &listed))
	found := false
	for _, c := range listed.CheckRuns {
		found = found || (c.ExternalID == external && c.ID == created.ID)
	}
	assert.True(t, found, "the check run is found again by its external id")

	done := map[string]any{
		"status": "completed", "conclusion": "success", "completed_at": time.Now().UTC().Format(time.RFC3339),
		"output": map[string]string{"title": "Dhow", "summary": "The run succeeded."},
	}
	require.Equal(t, http.StatusOK, call(t, http.MethodPatch, fmt.Sprintf("/repos/%s/check-runs/%d", repository, created.ID), wide.Token, done, nil))
	var final struct {
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
	}
	require.Equal(t, http.StatusOK, call(t, http.MethodGet, fmt.Sprintf("/repos/%s/check-runs/%d", repository, created.ID), wide.Token, nil, &final))
	assert.Equal(t, "completed", final.Status)
	assert.Equal(t, "success", final.Conclusion)
}
