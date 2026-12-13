package sources

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
)

const tokenRenewTimeout = 30 * time.Second

var ErrRenewalUnsupported = errors.New("this gitlab does not support renewing the project token")

type TokenRenewal struct {
	Renewed     int
	Failed      int
	Unsupported int
}

func (s *Service) RenewGitLabTokens(ctx context.Context) (TokenRenewal, error) {
	var out TokenRenewal
	for range config.GitLabTokenRenewBatch {
		now := s.now()
		r, err := s.queries().ClaimGitLabToken(ctx, sqlc.ClaimGitLabTokenParams{
			LeaseUntil: now.Add(config.GitLabRenewLease), Before: now.Add(config.GitLabTokenRenewBefore), Now: now,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		switch err := s.renewGitLabToken(ctx, r.OrganizationId, r.Id); {
		case err == nil:
			out.Renewed++
		case errors.Is(err, ErrRenewalUnsupported):
			out.Unsupported++
		default:
			out.Failed++
			s.log.ErrorContext(ctx, "a gitlab project token could not be renewed; the next pass after the lease retries",
				"repository_id", r.Id, "error", err)
		}
	}
	return out, nil
}

func (s *Service) markTokenLost(ctx context.Context, org, repo, project uuid.UUID, seen []byte) bool {
	ctx = context.WithoutCancel(ctx)
	n, err := s.queries().MarkGitLabTokenLost(ctx, sqlc.MarkGitLabTokenLostParams{ID: repo, OrganizationID: org, Seen: seen, Now: s.now()})
	if err != nil {
		s.log.ErrorContext(ctx, "a lost gitlab project token could not be marked; the next failure retries", "repository_id", repo, "error", err)
		return true
	}
	if n == 0 {
		return false
	}
	s.log.WarnContext(ctx, "gitlab refused the project token; commit statuses and the head check are off until the repository is linked again",
		"repository_id", repo)
	s.publishTokenEvent(ctx, eventbus.ProjectRepositoryAccessLost, org, repo, project)
	return true
}

func (s *Service) markRenewalUnsupported(ctx context.Context, r sqlc.Repository) error {
	ctx = context.WithoutCancel(ctx)
	n, err := s.queries().MarkGitLabRenewalUnsupported(ctx, sqlc.MarkGitLabRenewalUnsupportedParams{
		ID: r.Id, OrganizationID: r.OrganizationId, Seen: r.ApiTokenSealed, Now: s.now(),
	})
	if err != nil {
		return err
	}
	if n == 1 {
		s.log.WarnContext(ctx, "this gitlab cannot renew the project token; link the repository again before the token expires",
			"repository_id", r.Id)
		s.publishTokenEvent(ctx, eventbus.ProjectRepositoryNoRenewal, r.OrganizationId, r.Id, r.ProjectId)
	}
	return ErrRenewalUnsupported
}

func (s *Service) markStatusRefused(ctx context.Context, row sqlc.ClaimCommitStatusesRow) error {
	ctx = context.WithoutCancel(ctx)
	n, err := s.queries().MarkRepositoryStatusRefused(ctx, sqlc.MarkRepositoryStatusRefusedParams{
		ID: row.RepositoryId, OrganizationID: row.OrganizationId, Now: s.now(),
	})
	if err != nil {
		return err
	}
	if n == 1 {
		s.log.WarnContext(ctx, "GitLab refused the commit status: the project token has the Developer role and cannot set a status on a protected branch; allow Developers to merge to it, or statuses stay off there",
			"repository_id", row.RepositoryId)
		s.publishTokenEvent(ctx, eventbus.ProjectRepositoryStatusRefused, row.OrganizationId, row.RepositoryId, row.ProjectId)
	}
	return nil
}

func (s *Service) publishTokenEvent(ctx context.Context, name string, org, repo, project uuid.UUID) {
	err := s.bus.Publish(ctx, eventbus.Event{Name: name, Payload: eventbus.Audited{
		OrganizationIDs: []uuid.UUID{org}, TargetType: targetProject, TargetID: project.String(), Data: map[string]string{"Provider": models.ProviderGitLab},
	}})
	if err != nil {
		s.log.ErrorContext(ctx, "a gitlab token audit event could not be published", "repository_id", repo, "event", name, "error", err)
	}
}

func unusable(err error) bool {
	status := statusOf(err)
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

func (s *Service) tokenDead(ctx context.Context, base, token string, err error) bool {
	switch statusOf(err) {
	case http.StatusUnauthorized:
		return true
	case http.StatusForbidden:
		self, probeErr := s.gitlab.selfToken(ctx, base, token)
		if statusOf(probeErr) == http.StatusUnauthorized {
			return true
		}
		return probeErr == nil && self.gone()
	default:
		return false
	}
}

func (s *Service) tokenAlive(ctx context.Context, base, token string) bool {
	self, err := s.gitlab.selfToken(ctx, base, token)
	return err == nil && !self.gone()
}

func (s *Service) renewGitLabToken(ctx context.Context, org, id uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, tokenRenewTimeout)
	defer cancel()
	row, err := s.queries().GetGitLabRepository(ctx, sqlc.GetGitLabRepositoryParams{ID: id, OrganizationID: org})
	if err != nil {
		return err
	}
	r := row.Repository
	if !r.ExternalId.Valid || len(r.ApiTokenSealed) == 0 {
		return errors.New("the repository has no gitlab project token")
	}
	owner := keys.ProjectOwner(r.ProjectId)
	current, err := s.apiTokens.Open(ctx, owner, sealContext(contextGitLabAPI, r.Id), r.ApiTokenSealed)
	if err != nil {
		return err
	}
	now := s.now()
	expires := now.Add(config.GitLabTokenLifetime - 24*time.Hour)
	created, err := s.gitlab.rotateProjectToken(ctx, row.BaseUrl.String, string(current), r.ExternalId.String, expires)
	if status := statusOf(err); status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		return s.markRenewalUnsupported(ctx, r)
	}
	if unusable(err) {
		if s.tokenDead(ctx, row.BaseUrl.String, string(current), err) {
			s.markTokenLost(ctx, org, r.Id, r.ProjectId, r.ApiTokenSealed)
		}
		return err
	}
	if err != nil {
		return err
	}
	if created.Token == "" {
		s.markTokenLost(ctx, org, r.Id, r.ProjectId, r.ApiTokenSealed)
		return errors.New("gitlab answered the rotation without a token")
	}
	if err := s.storeRotated(ctx, r, created.Token, &expires, now); err != nil {
		s.markTokenLost(ctx, org, r.Id, r.ProjectId, r.ApiTokenSealed)
		return err
	}
	return nil
}

func (s *Service) storeRotated(ctx context.Context, r sqlc.Repository, token string, expires *time.Time, now time.Time) error {
	ctx = context.WithoutCancel(ctx)
	sealed, err := s.apiTokens.SealIn(ctx, s.queries(), keys.ProjectOwner(r.ProjectId), sealContext(contextGitLabAPI, r.Id), []byte(token))
	if err != nil {
		return err
	}
	n, err := s.queries().ReplaceGitLabToken(ctx, sqlc.ReplaceGitLabTokenParams{
		Sealed: sealed, ExpiresAt: expires, Now: now, ID: r.Id, OrganizationID: r.OrganizationId, Old: r.ApiTokenSealed,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("the repository changed while its token was renewed")
	}
	return nil
}

func (s *Service) projectTokenRevoker(ctx context.Context, q *sqlc.Queries, current sqlc.Repository) func() {
	none := func() {}
	if current.Provider != models.ProviderGitLab {
		return none
	}
	access, err := s.gitlabAccessWith(ctx, q, models.Repository{ID: current.Id, OrganizationID: current.OrganizationId})
	if err != nil {
		return none
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
		defer cancel()
		s.logUndo(ctx, s.gitlab.revokeSelf(ctx, access.base, access.token))
	}
}
