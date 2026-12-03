package sources

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
)

const (
	GitHubHookPath = config.WebhookPrefix + config.GitHubWebhookPath

	eventPush         = "push"
	eventPullRequest  = "pull_request"
	eventCheckRun     = "check_run"
	eventInstallation = "installation"

	actionDeleted   = "deleted"
	actionSuspend   = "suspend"
	actionUnsuspend = "unsuspend"
)

type GitHubHook struct {
	found  bool
	secret []byte
}

func (h GitHubHook) Known() bool { return h.found }

func (s *Service) OpenGitHubHook(ctx context.Context) (GitHubHook, error) {
	dummy, err := randomBytes(config.WebhookSecretBytes)
	if err != nil {
		return GitHubHook{}, err
	}
	row, err := s.queries().GitHubAppActive(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return GitHubHook{secret: dummy}, nil
	}
	if err != nil {
		return GitHubHook{}, err
	}
	secret, err := s.openGitHubWebhookSecret(ctx, row)
	if err != nil {
		s.log.ErrorContext(ctx, "the GitHub App webhook secret cannot be opened; check the keyring, then make the App again")
		return GitHubHook{secret: dummy}, nil
	}
	return GitHubHook{found: true, secret: secret}, nil
}

type githubIncoming struct {
	event    string
	delivery string
	digest   []byte
	now      time.Time
}

type githubEnvelope struct {
	Installation githubInstallRef `json:"Installation"`
	Repository   githubRepoRef    `json:"Repository"`
	Sender       struct {
		Login string `json:"Login"`
	} `json:"Sender"`
	Action string `json:"Action"`
}

type githubInstallRef struct {
	ID int64 `json:"Id"`
}

type githubRepoRef struct {
	ID int64 `json:"Id"`
}

func (s *Service) ReceiveGitHubFor(ctx context.Context, h GitHubHook, header http.Header, body []byte) (models.Received, error) {
	req := WebhookRequest{Header: header, Body: body, Secret: h.secret, Now: s.now()}
	proof, err := githubProvider{s: s}.VerifyWebhook(req)
	switch {
	case h.found && errors.Is(err, ErrDeliveryID):
		return models.Received{}, apperrors.ValidationFailed(apperrors.IErrorDetail{Field: "DeliveryId", Message: apperrors.KeyWebhookDeliveryIDMissing})
	case err != nil || !h.found:
		return models.Received{}, apperrors.WebhookRejected()
	}
	digest := sha256.Sum256(body)
	in := githubIncoming{event: eventName(header.Get(HeaderGitHubEvent)), delivery: proof.DeliveryID, digest: digest[:], now: req.Now}
	var env githubEnvelope
	if err := decodeLoose(body, &env); err != nil {
		return models.Received{}, apperrors.ValidationFailed(apperrors.IErrorDetail{Field: "Payload", Message: messageInvalidValue})
	}
	var out models.Received
	switch in.event {
	case eventInstallation:
		out, err = s.githubInstallationEvent(ctx, env)
	case eventPush, eventPullRequest, eventCheckRun:
		out, err = s.githubRepositoryEvent(ctx, in, env, body)
	default:
		out = models.Received{Outcome: models.OutcomeIgnored, Reason: models.ReasonEventNotSupported}
	}
	return out, githubOutage(err)
}

func githubOutage(err error) error {
	var limited *RateLimitedError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &limited):
		return apperrors.RateLimited(limited.RetryAfter)
	case errors.Is(err, ErrGitHubUnavailable), errors.Is(err, ErrGitHubResponse), errors.Is(err, ErrGitHubDenied):
		e := apperrors.ServiceUnavailable()
		e.RetryAfter = config.GitHubFailureRetry
		return e
	default:
		return err
	}
}

func (s *Service) githubInstallationEvent(ctx context.Context, env githubEnvelope) (models.Received, error) {
	ignored := models.Received{Outcome: models.OutcomeIgnored, Reason: models.ReasonEventNotSupported}
	if env.Installation.ID <= 0 || (env.Action != actionDeleted && env.Action != actionSuspend && env.Action != actionUnsuspend) {
		return ignored, nil
	}
	truth, err := s.installationTruth(ctx, env.Installation.ID)
	if err != nil {
		return models.Received{}, err
	}
	id := env.Installation.ID
	rows, err := s.queries().GitHubConnectionSetState(ctx, sqlc.GitHubConnectionSetStateParams{State: truth, InstallationID: int8Of(id), Now: s.now()})
	if err != nil {
		return models.Received{}, err
	}
	if truth != models.ConnectionActive {
		s.github.drop(id)
	}
	for _, r := range rows {
		if truth == models.ConnectionActive {
			continue
		}
		data := map[string]string{"Provider": models.ProviderGitHub, "Reason": truth}
		if err := s.auditConnection(ctx, eventbus.ProjectGitConnectionClosed, nil, r.OrganizationId, r.Id, data); err != nil {
			return models.Received{}, err
		}
	}
	return models.Received{Outcome: models.OutcomeTriggered}, nil
}

func (s *Service) installationTruth(ctx context.Context, installation int64) (string, error) {
	jwt, err := s.appJWT(ctx)
	if err != nil {
		return "", err
	}
	found, err := s.github.api.installation(ctx, jwt, installation)
	switch {
	case errors.Is(err, ErrGitHubNotFound):
		return models.ConnectionRevoked, nil
	case err != nil:
		return "", err
	case found.SuspendedAt != nil:
		return models.ConnectionSuspended, nil
	default:
		return models.ConnectionActive, nil
	}
}

func githubHookID(repo [16]byte) string {
	sum := sha256.Sum256(append([]byte("github:"), repo[:]...))
	const hexDigits = "0123456789abcdef"
	out := make([]byte, 0, 2*config.WebhookHookIDBytes)
	for _, b := range sum[:config.WebhookHookIDBytes] {
		out = append(out, hexDigits[b>>4], hexDigits[b&0x0f])
	}
	return string(out)
}

func externalID(id int64) string { return strconv.FormatInt(id, 10) }

func int8Of(v int64) pgtype.Int8 { return pgtype.Int8{Int64: v, Valid: true} }
