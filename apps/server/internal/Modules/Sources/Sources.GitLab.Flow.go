package sources

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	ratelimit "github.com/Khaymah/dhow/apps/server/internal/Core/RateLimit"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
)

const (
	limitGitLabFlow = "gitlab-flow-user"
	revokeTimeout   = 10 * time.Second
)

func gitlabFailure(err error) error {
	var se *gitlabStatusError
	if errors.As(err, &se) && se.Status == http.StatusTooManyRequests {
		return apperrors.RateLimited(se.RetryAfter)
	}
	return apperrors.GitLabUnavailable(err)
}

func (s *Service) chargeFlow(ctx context.Context, user uuid.UUID) error {
	d, err := s.limiter.Take(ctx, ratelimit.Limit{Name: limitGitLabFlow, Max: config.GitLabFlowsPerUser, Window: config.GitLabFlowWindow}, user.String())
	if err != nil {
		return err
	}
	return d.Err()
}

func (s *Service) freeProject(ctx context.Context, q *sqlc.Queries, org, project uuid.UUID) error {
	if err := activeProject(ctx, q, org, project); err != nil {
		return err
	}
	_, err := q.GetRepositoryByProject(ctx, sqlc.GetRepositoryByProjectParams{ProjectID: project, OrganizationID: org})
	switch {
	case err == nil:
		return apperrors.RepositoryAlreadyLinked()
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	default:
		return err
	}
}

func (s *Service) StartGitLab(ctx context.Context, org, project uuid.UUID, in models.GitLabFlowInput) (models.GitLabFlow, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.GitLabFlow{}, err
	}
	base, ae := normalizeBase(in.BaseURL)
	if ae != nil {
		return models.GitLabFlow{}, ae
	}
	remote, ae := checkProject(in.Project)
	if ae != nil {
		return models.GitLabFlow{}, ae
	}
	if s.publicURL == "" {
		return models.GitLabFlow{}, apperrors.GitLabPublicURLMissing()
	}
	if err := s.freeProject(ctx, s.queries(), org, project); err != nil {
		return models.GitLabFlow{}, err
	}
	app, err := s.gitlabApplication(ctx, base.URL)
	if err != nil {
		return models.GitLabFlow{}, err
	}
	defer clear(app.secret)
	if err := s.chargeFlow(ctx, p.UserID); err != nil {
		return models.GitLabFlow{}, err
	}
	state, stateHash, err := auth.NewSessionToken(config.SessionTokenBytes)
	if err != nil {
		return models.GitLabFlow{}, err
	}
	now := s.now()
	expires := now.Add(config.GitLabFlowTTL)
	_, err = s.queries().InsertGitLabFlow(ctx, sqlc.InsertGitLabFlowParams{
		StateHash: stateHash, UserID: p.UserID, OrganizationID: &org, ProjectID: &project, BaseUrl: text(base.URL),
		RemoteProject: text(remote), ExpiresAt: expires, Now: now,
	})
	if err != nil {
		return models.GitLabFlow{}, err
	}
	query := url.Values{
		"client_id": {app.clientID}, "redirect_uri": {s.redirectURI()}, "response_type": {"code"}, "state": {state},
		"scope": {config.GitLabRequiredScope}, "code_challenge": {pkceChallenge(pkceVerifier(app.secret, state))},
		"code_challenge_method": {"S256"},
	}
	return models.GitLabFlow{AuthorizeURL: base.URL + "/oauth/authorize?" + query.Encode(), ExpiresAt: expires}, nil
}

type gitlabSession struct {
	base  gitlabBase
	app   gitlabApp
	token string
}

func (s *Service) takeFlow(ctx context.Context, p auth.Principal, org, project uuid.UUID, state string) (sqlc.TakeGitLabFlowRow, error) {
	hash, ok := auth.HashSessionToken(state, config.SessionTokenBytes)
	if !ok {
		return sqlc.TakeGitLabFlowRow{}, apperrors.GitLabFlowInvalid()
	}
	row, err := s.queries().TakeGitLabFlow(ctx, sqlc.TakeGitLabFlowParams{
		StateHash: hash, UserID: p.UserID, OrganizationID: &org, ProjectID: &project, Now: s.now(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.TakeGitLabFlowRow{}, apperrors.GitLabFlowInvalid()
	}
	return row, err
}

func (s *Service) exchangeCode(ctx context.Context, sess *gitlabSession, state, code string) error {
	form := url.Values{
		"client_id": {sess.app.clientID}, "client_secret": {string(sess.app.secret)}, "code": {code}, "grant_type": {"authorization_code"},
		"redirect_uri": {s.redirectURI()}, "code_verifier": {pkceVerifier(sess.app.secret, state)},
	}
	token, err := s.gitlab.exchange(ctx, sess.base.URL, form)
	switch status := statusOf(err); {
	case status == http.StatusBadRequest || status == http.StatusUnauthorized:
		return apperrors.GitLabFlowInvalid()
	case err != nil:
		return gitlabFailure(err)
	case token == "":
		return apperrors.GitLabFlowInvalid()
	}
	sess.token = token
	return nil
}

func (s *Service) vetToken(ctx context.Context, sess gitlabSession) error {
	info, err := s.gitlab.tokenInfo(ctx, sess.base.URL, sess.token)
	switch {
	case statusOf(err) == http.StatusUnauthorized:
		return apperrors.GitLabFlowInvalid()
	case err != nil:
		return gitlabFailure(err)
	case info.Application.UID != sess.app.clientID:
		return apperrors.GitLabFlowInvalid()
	case !info.has(config.GitLabRequiredScope):
		return apperrors.GitLabScopeMissing()
	}
	return nil
}

func (s *Service) revokeToken(ctx context.Context, sess gitlabSession) {
	if sess.token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
	defer cancel()
	form := url.Values{"client_id": {sess.app.clientID}, "client_secret": {string(sess.app.secret)}, "token": {sess.token}}
	if err := s.gitlab.revoke(ctx, sess.base.URL, form); err != nil {
		s.log.WarnContext(ctx, "the gitlab sign-in token could not be revoked; it expires on its own", "error", err)
	}
}

func (s *Service) lookupProject(ctx context.Context, sess gitlabSession, remote string) (gitlabProject, error) {
	proj, err := s.gitlab.project(ctx, sess.base.URL, sess.token, remote)
	switch status := statusOf(err); {
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusNotFound:
		return gitlabProject{}, apperrors.GitLabProjectAccess()
	case err != nil:
		return gitlabProject{}, gitlabFailure(err)
	case proj.ID <= 0 || proj.level() < config.GitLabMaintainerLevel:
		return gitlabProject{}, apperrors.GitLabProjectAccess()
	}
	return proj, nil
}
