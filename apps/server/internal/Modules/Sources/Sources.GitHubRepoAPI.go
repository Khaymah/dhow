package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/gitref"
)

const (
	refKindCommit = "commit"
	refKindTag    = "tag"
)

func (g *githubAPI) repoPath(fullName string) (string, error) {
	if !fullNameOK(fullName) {
		return "", fmt.Errorf("%w: the repository name is not valid", ErrGitHubRejected)
	}
	owner, repo, _ := strings.Cut(fullName, "/")
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo), nil
}

func cleanFilePath(path string) (string, error) {
	if path == "" || strings.ContainsAny(path, "\x00\\") || strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") {
		return "", fmt.Errorf("%w: the file path is not valid", ErrGitHubRejected)
	}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("%w: the file path is not valid", ErrGitHubRejected)
		}
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/"), nil
}

func (g *githubAPI) file(ctx context.Context, token, fullName, sha, path string) ([]byte, error) {
	base, err := g.repoPath(fullName)
	if err != nil {
		return nil, err
	}
	clean, err := cleanFilePath(path)
	if err != nil {
		return nil, err
	}
	if !gitref.ValidSha(sha) {
		return nil, fmt.Errorf("%w: the commit is not valid", ErrGitHubRejected)
	}
	return g.send(ctx, apiRequest{
		method: http.MethodGet, url: g.api + base + "/contents/" + clean + "?ref=" + sha, bearer: token, accept: acceptRaw,
		limit: config.GitHubDefinitionMax + 1,
	})
}

type ghRef struct {
	Object struct {
		Type string `json:"Type"`
		Sha  string `json:"Sha"`
	} `json:"Object"`
}

func (g *githubAPI) headOf(ctx context.Context, token, fullName, ref string) (string, error) {
	parsed, err := gitref.Parse(ref)
	if err != nil || (parsed.Kind != gitref.KindBranch && parsed.Kind != gitref.KindTag) {
		return "", fmt.Errorf("%w: the ref is not a branch or a tag", ErrGitHubRejected)
	}
	base, err := g.repoPath(fullName)
	if err != nil {
		return "", err
	}
	var out ghRef
	if err := g.getJSON(ctx, token, base+"/git/ref/"+escapeRef(strings.TrimPrefix(parsed.Full, "refs/")), &out); err != nil {
		return "", err
	}
	sha := out.Object.Sha
	if out.Object.Type == refKindTag {
		sha, err = g.peelTag(ctx, token, base, sha)
		if err != nil {
			return "", err
		}
	} else if out.Object.Type != refKindCommit {
		return "", fmt.Errorf("%w: the ref points to an unexpected object", ErrGitHubResponse)
	}
	if !gitref.ValidSha(sha) {
		return "", fmt.Errorf("%w: the commit is not valid", ErrGitHubResponse)
	}
	return sha, nil
}

func escapeRef(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func (g *githubAPI) peelTag(ctx context.Context, token, base, sha string) (string, error) {
	if !gitref.ValidSha(sha) {
		return "", fmt.Errorf("%w: the tag is not valid", ErrGitHubResponse)
	}
	var tag ghRef
	if err := g.getJSON(ctx, token, base+"/git/tags/"+sha, &tag); err != nil {
		return "", err
	}
	if tag.Object.Type != refKindCommit {
		return "", fmt.Errorf("%w: the tag does not point to a commit", ErrGitHubResponse)
	}
	return tag.Object.Sha, nil
}

type ghPullSide struct {
	Ref  string `json:"Ref"`
	Sha  string `json:"Sha"`
	Repo *struct {
		ID int64 `json:"Id"`
	} `json:"Repo"`
}

type ghPull struct {
	Number int        `json:"Number"`
	State  string     `json:"State"`
	Head   ghPullSide `json:"Head"`
	Base   ghPullSide `json:"Base"`
}

func (g *githubAPI) pull(ctx context.Context, token, fullName string, number int) (ghPull, error) {
	base, err := g.repoPath(fullName)
	if err != nil {
		return ghPull{}, err
	}
	var out ghPull
	if err := g.getJSON(ctx, token, base+"/pulls/"+strconv.Itoa(number), &out); err != nil {
		return ghPull{}, err
	}
	if out.Number != number || !gitref.ValidSha(out.Head.Sha) || !gitref.ValidSha(out.Base.Sha) || out.Base.Repo == nil {
		return ghPull{}, fmt.Errorf("%w: the pull request is incomplete", ErrGitHubResponse)
	}
	return out, nil
}

type ghCheckOutput struct {
	Title   string
	Summary string
}

type ghCheckRun struct {
	Name       string
	HeadSha    string
	ExternalID string
	DetailsURL string
	Status     string
	Conclusion string
	StartedAt  string
	Completed  string
	Output     *ghCheckOutput
}

func withoutEmpty(in map[string]any) map[string]any {
	for key, value := range in {
		if value == nil || value == "" {
			delete(in, key)
		}
	}
	return in
}

func (r ghCheckRun) payload() map[string]any {
	var output any
	if r.Output != nil {
		output = map[string]any{"title": r.Output.Title, "summary": r.Output.Summary}
	}
	return withoutEmpty(map[string]any{
		"status": r.Status, "name": r.Name, "head_sha": r.HeadSha, "external_id": r.ExternalID,
		"details_url": r.DetailsURL, "conclusion": r.Conclusion, "started_at": r.StartedAt,
		"completed_at": r.Completed, "output": output,
	})
}

func (g *githubAPI) findCheckRun(ctx context.Context, token, fullName string, appID int64, sha, externalID string) (int64, bool, error) {
	base, err := g.repoPath(fullName)
	if err != nil {
		return 0, false, err
	}
	if !gitref.ValidSha(sha) {
		return 0, false, fmt.Errorf("%w: the commit is not valid", ErrGitHubRejected)
	}
	query := "?check_name=" + url.QueryEscape(config.GitHubCheckName) + "&app_id=" + strconv.FormatInt(appID, 10) + "&per_page=100"
	var out struct {
		CheckRuns []struct {
			ID         int64  `json:"Id"`
			ExternalID string `json:"External_id"`
		} `json:"Check_runs"`
	}
	if err := g.getJSON(ctx, token, base+"/commits/"+sha+"/check-runs"+query, &out); err != nil {
		return 0, false, err
	}
	for _, c := range out.CheckRuns {
		if c.ExternalID == externalID {
			return c.ID, true, nil
		}
	}
	return 0, false, nil
}

func (g *githubAPI) createCheckRun(ctx context.Context, token, fullName string, run ghCheckRun) error {
	base, err := g.repoPath(fullName)
	if err != nil {
		return err
	}
	_, err = g.send(ctx, apiRequest{method: http.MethodPost, url: g.api + base + "/check-runs", bearer: token, body: run.payload()})
	return err
}

func (g *githubAPI) updateCheckRun(ctx context.Context, token, fullName string, id int64, run ghCheckRun) error {
	base, err := g.repoPath(fullName)
	if err != nil {
		return err
	}
	_, err = g.send(ctx, apiRequest{
		method: http.MethodPatch, url: g.api + base + "/check-runs/" + strconv.FormatInt(id, 10), bearer: token, body: run.payload(),
	})
	return err
}
