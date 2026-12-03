package sources

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
	"github.com/Khaymah/dhow/internal/gitref"
	"github.com/Khaymah/dhow/internal/gitsource"
)

const credentialToken = "token"

var ErrCheckoutScope = errors.New("github gave a checkout token with a wider scope than asked for")

type githubAccess struct {
	Org          uuid.UUID
	FullName     string
	CloneURL     string
	ExternalID   int64
	Installation int64
}

func (s *Service) githubAccessOf(ctx context.Context, org, repo uuid.UUID) (githubAccess, error) {
	row, err := s.queries().GitHubAccessByRepository(ctx, sqlc.GitHubAccessByRepositoryParams{ID: repo, OrganizationID: org})
	if err != nil {
		return githubAccess{}, err
	}
	external, err := strconv.ParseInt(row.ExternalId.String, 10, 64)
	if err != nil || external <= 0 || !row.InstallationId.Valid {
		return githubAccess{}, fmt.Errorf("the repository %s has no GitHub identity", repo)
	}
	if row.ConnectionDeleted || row.ConnectionState != models.ConnectionActive {
		return githubAccess{}, errConnectionClosed{state: row.ConnectionState, deleted: row.ConnectionDeleted}
	}
	return githubAccess{Org: org, FullName: row.FullName, CloneURL: row.CloneUrl, ExternalID: external, Installation: row.InstallationId.Int64}, nil
}

type errConnectionClosed struct {
	state   string
	deleted bool
}

func (e errConnectionClosed) Error() string {
	return "the GitHub connection of the repository is " + e.state
}

func (e errConnectionClosed) final() bool { return e.deleted || e.state == models.ConnectionRevoked }

func (s *Service) appJWT(ctx context.Context) (string, error) {
	row, err := s.activeGitHubApp(ctx, s.queries())
	if err != nil {
		return "", err
	}
	key, err := s.openGitHubKey(ctx, row)
	if err != nil {
		return "", err
	}
	return SignAppJWT(key, row.AppId, s.now())
}

func (g *githubState) apiToken(ctx context.Context, s *Service, installation int64) (string, error) {
	g.mu.Lock()
	c, ok := g.tokens[installation]
	g.mu.Unlock()
	if ok && s.now().Before(c.until) {
		return c.value, nil
	}
	jwt, err := s.appJWT(ctx)
	if err != nil {
		return "", err
	}
	tok, err := g.api.installationToken(ctx, jwt, installation, nil)
	if err != nil {
		return "", err
	}
	until := s.now().Add(config.GitHubTokenCacheFor)
	if limit := tok.ExpiresAt.Add(-config.GitHubTokenSafety); limit.Before(until) {
		until = limit
	}
	g.mu.Lock()
	g.tokens[installation] = cachedToken{value: tok.Token, until: until}
	g.mu.Unlock()
	return tok.Token, nil
}

func (g *githubState) drop(installation int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.tokens, installation)
}

func (g *githubState) withToken(ctx context.Context, s *Service, installation int64, call func(token string) error) error {
	for attempt := range 2 {
		token, err := g.apiToken(ctx, s, installation)
		if err != nil {
			return err
		}
		err = call(token)
		if !errors.Is(err, ErrGitHubDenied) || attempt == 1 {
			return err
		}
		g.drop(installation)
	}
	return nil
}

type githubProvider struct {
	s *Service
}

func (githubProvider) Name() string { return models.ProviderGitHub }

func githubDeliveryID(r WebhookRequest) (string, error) {
	v, ok := single(r.Header, HeaderGitHubDelivery)
	if !ok || v == "" || !deliveryIDPattern.MatchString(v) {
		return "", ErrDeliveryID
	}
	return v, nil
}

func (githubProvider) VerifyWebhook(r WebhookRequest) (Proof, error) { return VerifyGitHubWebhook(r) }

func VerifyGitHubWebhook(r WebhookRequest) (Proof, error) {
	value, ok := single(r.Header, HeaderHubSignature)
	if !ok || !strings.HasPrefix(value, hubPrefix) || len(r.Secret) == 0 {
		return Proof{}, ErrSignature
	}
	if err := verifyHex(strings.TrimPrefix(value, hubPrefix), true, r); err != nil {
		return Proof{}, err
	}
	id, err := githubDeliveryID(r)
	if err != nil {
		return Proof{}, err
	}
	return Proof{Format: FormatHub, DeliveryID: id}, nil
}

func (githubProvider) ParseEvent(r WebhookRequest, _ Proof) (models.Event, error) {
	name := eventName(r.Header.Get(HeaderGitHubEvent))
	if name != "push" {
		return models.Event{Name: name, Ignore: models.ReasonEventNotSupported}, nil
	}
	var p githubPush
	if err := decodeLoose(r.Body, &p); err != nil {
		return models.Event{}, err
	}
	return eventOf(p.Ref, p.After, p.Sender.Login)
}

func (p githubProvider) FetchFile(ctx context.Context, repo models.Repository, sha, path string) ([]byte, error) {
	a, err := p.s.githubAccessOf(ctx, repo.OrganizationID, repo.ID)
	if err != nil {
		return nil, err
	}
	var out []byte
	err = p.s.github.withToken(ctx, p.s, a.Installation, func(token string) error {
		var err error
		out, err = p.s.github.api.file(ctx, token, a.ExternalID, sha, path)
		return err
	})
	return out, err
}

func (p githubProvider) ResolveRef(ctx context.Context, repo models.Repository, ref string) (string, error) {
	a, err := p.s.githubAccessOf(ctx, repo.OrganizationID, repo.ID)
	if err != nil {
		return "", err
	}
	return p.s.github.headOfRef(ctx, p.s, a, ref)
}

func (g *githubState) headOfRef(ctx context.Context, s *Service, a githubAccess, ref string) (string, error) {
	parsed, err := gitref.Parse(ref)
	if err != nil {
		return "", fmt.Errorf("%w: the ref is not valid", ErrGitHubRejected)
	}
	var head string
	err = g.withToken(ctx, s, a.Installation, func(token string) error {
		var err error
		if parsed.Kind == gitref.KindPullRequest {
			var pr ghPull
			if pr, err = g.api.pull(ctx, token, a.FullName, parsed.Number); err == nil {
				head = pr.Head.Sha
			}
			return err
		}
		head, err = g.api.headOf(ctx, token, a.FullName, ref)
		return err
	})
	return head, err
}

func (p githubProvider) MintCheckoutCredential(ctx context.Context, repo models.Repository) (Credential, error) {
	a, err := p.s.githubAccessOf(ctx, repo.OrganizationID, repo.ID)
	if err != nil {
		return Credential{}, err
	}
	jwt, err := p.s.appJWT(ctx)
	if err != nil {
		return Credential{}, err
	}
	tok, err := p.s.github.api.installationToken(ctx, jwt, a.Installation, checkoutScope(a.ExternalID))
	if err != nil {
		return Credential{}, err
	}
	if err := checkoutScopeOK(tok, a.ExternalID); err != nil {
		return Credential{}, err
	}
	u, err := p.s.currentCloneURL(ctx, repo, a, tok.Token)
	if err != nil {
		return Credential{}, err
	}
	return Credential{Kind: credentialToken, Secret: []byte(tok.Token), URL: u.String()}, nil
}

func (s *Service) currentCloneURL(ctx context.Context, repo models.Repository, a githubAccess, token string) (gitsource.URL, error) {
	found, err := s.github.api.repository(ctx, token, a.ExternalID)
	if err != nil {
		return gitsource.URL{}, err
	}
	u, err := gitsource.Parse(s.github.api.web + "/" + found.FullName + ".git")
	if err != nil {
		return gitsource.URL{}, fmt.Errorf("%w: the repository name is not usable", ErrGitHubResponse)
	}
	if found.FullName != a.FullName {
		_, err = s.queries().GitHubRepositoryRename(ctx, sqlc.GitHubRepositoryRenameParams{
			ID: repo.ID, OrganizationID: repo.OrganizationID, FullName: found.FullName, CloneUrl: u.String(),
			DefaultBranch: found.DefaultBranch, Now: s.now(),
		})
	}
	return u, err
}

func checkoutScopeOK(tok ghToken, repository int64) error {
	if tok.Permissions["contents"] != "read" {
		return ErrCheckoutScope
	}
	for name, level := range tok.Permissions {
		if name != "contents" && (name != "metadata" || level != "read") {
			return ErrCheckoutScope
		}
	}
	if len(tok.Repositories) != 1 || tok.Repositories[0].ID != repository {
		return ErrCheckoutScope
	}
	return nil
}

func checkRunFor(r StatusReport, now time.Time) ghCheckRun {
	stamp := now.UTC().Format(time.RFC3339)
	run := ghCheckRun{
		Name: config.GitHubCheckName, HeadSha: r.Sha, ExternalID: r.RunID, DetailsURL: r.TargetURL,
		Output: &ghCheckOutput{Title: config.GitHubCheckTitle},
	}
	switch r.State {
	case StatusPending:
		run.Status, run.Output.Summary = "queued", "The run is waiting to start."
	case StatusRunning:
		run.Status, run.StartedAt, run.Output.Summary = "in_progress", stamp, "The run is in progress."
	case StatusSuccess:
		run.Status, run.Conclusion, run.Completed, run.Output.Summary = "completed", "success", stamp, "The run succeeded."
	case StatusCanceled:
		run.Status, run.Conclusion, run.Completed, run.Output.Summary = "completed", "cancelled", stamp, "The run was canceled."
	default:
		run.Status, run.Conclusion, run.Completed, run.Output.Summary = "completed", "failure", stamp, "The run failed."
	}
	return run
}

func (p githubProvider) ReportStatus(ctx context.Context, repo models.Repository, report StatusReport) error {
	a, err := p.s.githubAccessOf(ctx, repo.OrganizationID, repo.ID)
	var closed errConnectionClosed
	if errors.As(err, &closed) && closed.final() {
		return ErrUnsupported
	}
	if err != nil {
		return err
	}
	row, err := p.s.activeGitHubApp(ctx, p.s.queries())
	if err != nil {
		return err
	}
	run := checkRunFor(report, p.s.now())
	return p.s.github.withToken(ctx, p.s, a.Installation, func(token string) error {
		api := p.s.github.api
		id, found, err := api.findCheckRun(ctx, token, a.FullName, row.AppId, report.Sha, report.RunID)
		if err != nil {
			return err
		}
		if !found {
			return api.createCheckRun(ctx, token, a.FullName, run)
		}
		run.HeadSha, run.ExternalID = "", ""
		return api.updateCheckRun(ctx, token, a.FullName, id, run)
	})
}

func (s *Service) FetchDefinition(ctx context.Context, org, repo uuid.UUID, sha, path string) ([]byte, bool, error) {
	out, err := githubProvider{s: s}.FetchFile(ctx, models.Repository{ID: repo, OrganizationID: org}, sha, path)
	if errors.Is(err, ErrGitHubNotFound) {
		return nil, false, nil
	}
	var rl *RateLimitedError
	if errors.As(err, &rl) {
		return nil, false, apperrors.RateLimited(rl.RetryAfter)
	}
	return out, err == nil, err
}
