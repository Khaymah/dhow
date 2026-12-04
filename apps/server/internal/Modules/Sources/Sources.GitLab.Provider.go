package sources

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
	"github.com/Khaymah/dhow/internal/gitref"
)

const (
	HeaderGitLabToken     = "X-Gitlab-Token" //nolint:gosec // A header name, not a credential. allow-secret
	HeaderGitLabEvent     = "X-Gitlab-Event"
	HeaderGitLabEventUUID = "X-Gitlab-Event-UUID"

	FormatGitLab  = "gitlab"
	gitlabPush    = "Push Hook"
	gitlabTagPush = "Tag Push Hook"
	statusContext = "dhow"
	statusMaxText = 255
)

var ErrRefGone = errors.New("the ref no longer exists")

var ErrTokenUnusable = errors.New("the gitlab project token is lost")

var gitlabStates = map[string]string{
	StatusPending: "pending", StatusRunning: "running", StatusSuccess: "success", StatusFailed: "failed", StatusCanceled: "canceled",
}

type gitlabProvider struct {
	svc *Service
}

func (gitlabProvider) Name() string { return models.ProviderGitLab }

func (gitlabProvider) VerifyWebhook(r WebhookRequest) (Proof, error) { return VerifyGitLabWebhook(r) }

func VerifyGitLabWebhook(r WebhookRequest) (Proof, error) {
	values := r.Header.Values(HeaderGitLabToken)
	if len(values) != 1 || values[0] == "" {
		return Proof{}, ErrSignature
	}
	got, want := sha256.Sum256([]byte(values[0])), sha256.Sum256(r.Secret)
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		return Proof{}, ErrSignature
	}
	return Proof{Format: FormatGitLab, DeliveryID: gitlabDeliveryID(r)}, nil
}

func gitlabDeliveryID(r WebhookRequest) string {
	if v := r.Header.Get(HeaderGitLabEventUUID); v != "" && len(v) <= config.GitLabEventUUIDMax && deliveryIDPattern.MatchString(v) {
		return v
	}
	sum := sha256.Sum256(r.Body)
	return "d-" + hex.EncodeToString(sum[:16])
}

func gitlabString(raw map[string]json.RawMessage, key string) string {
	var v string
	if json.Unmarshal(raw[key], &v) != nil {
		return ""
	}
	return v
}

func (gitlabProvider) ParseEvent(r WebhookRequest, p Proof) (models.Event, error) {
	return ParseGitLabEvent(r, p)
}

func ParseGitLabEvent(r WebhookRequest, _ Proof) (models.Event, error) {
	name := r.Header.Get(HeaderGitLabEvent)
	if name != gitlabPush && name != gitlabTagPush {
		return models.Event{Name: gitlabEventName(name), Ignore: models.ReasonEventNotSupported}, nil
	}
	var raw map[string]json.RawMessage
	if err := decodeLoose(r.Body, &raw); err != nil {
		return models.Event{}, err
	}
	sha := gitlabString(raw, "checkout_sha")
	if sha == "" {
		sha = gitlabString(raw, "after")
	}
	actor := gitlabString(raw, "user_username")
	ev, err := eventOf(gitlabString(raw, "ref"), sha, actor)
	if err != nil {
		return models.Event{}, err
	}
	if (name == gitlabTagPush) != strings.HasPrefix(ev.Ref, gitref.PrefixTag) {
		return models.Event{}, ErrPayload
	}
	return ev, nil
}

func gitlabEventName(header string) string {
	switch header {
	case "Merge Request Hook":
		return "merge_request"
	case "Pipeline Hook":
		return "pipeline"
	default:
		return "other"
	}
}

func (gitlabProvider) FetchFile(context.Context, models.Repository, string, string) ([]byte, error) {
	return nil, ErrUnsupported
}

func (g gitlabProvider) MintCheckoutCredential(ctx context.Context, repo models.Repository) (Credential, error) {
	return genericProvider{keys: g.svc}.MintCheckoutCredential(ctx, repo)
}

type gitlabAccessRow struct {
	org     uuid.UUID
	id      uuid.UUID
	project uuid.UUID
	base    string
	remote  string
	token   string
}

func (s *Service) gitlabAccessFor(ctx context.Context, repo models.Repository) (gitlabAccessRow, error) {
	row, err := s.queries().GetGitLabRepository(ctx, sqlc.GetGitLabRepositoryParams{ID: repo.ID, OrganizationID: repo.OrganizationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return gitlabAccessRow{}, ErrUnsupported
	}
	if err != nil {
		return gitlabAccessRow{}, err
	}
	r := row.Repository
	if len(r.ApiTokenSealed) == 0 || !r.ExternalId.Valid {
		return gitlabAccessRow{}, ErrUnsupported
	}
	if r.ApiTokenLostAt != nil {
		return gitlabAccessRow{}, ErrTokenUnusable
	}
	token, err := s.apiTokens.Open(ctx, keys.ProjectOwner(r.ProjectId), sealContext(contextGitLabAPI, r.Id), r.ApiTokenSealed)
	if err != nil {
		return gitlabAccessRow{}, err
	}
	return gitlabAccessRow{org: r.OrganizationId, id: r.Id, project: r.ProjectId, base: row.BaseUrl.String, remote: r.ExternalId.String, token: string(token)}, nil
}

func (g gitlabProvider) ResolveRef(ctx context.Context, repo models.Repository, ref string) (string, error) {
	parsed, err := gitref.Parse(ref)
	if err != nil || (parsed.Kind != gitref.KindBranch && parsed.Kind != gitref.KindTag) {
		return "", ErrPayload
	}
	access, err := g.svc.gitlabAccessFor(ctx, repo)
	if err != nil {
		return "", err
	}
	kind, name := "branches", strings.TrimPrefix(ref, gitref.PrefixBranch)
	if parsed.Kind == gitref.KindTag {
		kind, name = "tags", strings.TrimPrefix(ref, gitref.PrefixTag)
	}
	sha, err := g.svc.gitlab.head(ctx, access.base, access.token, access.remote, kind, name)
	if unusable(err) {
		g.svc.markTokenLost(ctx, access.org, access.id, access.project)
		return "", ErrTokenUnusable
	}
	switch {
	case statusOf(err) == http.StatusNotFound:
		return "", ErrRefGone
	case err != nil:
		return "", err
	}
	return sha, nil
}

func (g gitlabProvider) ReportStatus(ctx context.Context, repo models.Repository, report StatusReport) error {
	access, err := g.svc.gitlabAccessFor(ctx, repo)
	if err != nil {
		return err
	}
	state, ok := gitlabStates[report.State]
	if !ok {
		return ErrPayload
	}
	body := map[string]any{"state": state, "name": statusContext}
	if report.TargetURL != "" && len(report.TargetURL) <= statusMaxText {
		maps.Copy(body, map[string]any{"target_url": report.TargetURL})
	}
	err = g.svc.gitlab.setStatus(ctx, access.base, access.token, access.remote, report.Sha, body)
	if unusable(err) {
		g.svc.markTokenLost(ctx, access.org, access.id, access.project)
		return ErrTokenUnusable
	}
	if transitionRefused(err) {
		return nil
	}
	return err
}

func (s *Service) checkHead(ctx context.Context, p Provider, repo sqlc.Repository, ev *models.Event) error {
	if ev.Ignore != "" || ev.Sha == "" || repo.Provider == models.ProviderGeneric {
		return nil
	}
	head, err := p.ResolveRef(ctx, s.repositoryOf(repo), ev.Ref)
	switch {
	case errors.Is(err, ErrUnsupported):
		return nil
	case errors.Is(err, ErrTokenUnusable):
		ev.Note = models.NoteHeadUnchecked
	case errors.Is(err, ErrRefGone):
		ev.Ignore = models.ReasonSuperseded
	case err != nil:
		s.log.ErrorContext(ctx, "the head of a ref could not be checked, so the webhook was refused; the sender retries",
			"repository_id", repo.Id, "error", err)
		return busy()
	case head != ev.Sha:
		ev.Ignore = models.ReasonSuperseded
	}
	return nil
}
