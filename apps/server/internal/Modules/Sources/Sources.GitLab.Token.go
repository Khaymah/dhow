package sources

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
)

const tokenRenewTimeout = 30 * time.Second

type TokenRenewal struct {
	Renewed int
	Failed  int
}

func (s *Service) RenewGitLabTokens(ctx context.Context) (TokenRenewal, error) {
	now := s.now()
	rows, err := s.queries().ClaimGitLabTokens(ctx, sqlc.ClaimGitLabTokensParams{
		LeaseUntil: now.Add(config.GitLabRenewLease), Before: now.Add(config.GitLabTokenRenewBefore), Now: now, Batch: config.GitLabTokenRenewBatch,
	})
	if err != nil {
		return TokenRenewal{}, err
	}
	var out TokenRenewal
	for _, r := range rows {
		if err := s.renewGitLabToken(ctx, r.OrganizationId, r.Id); err != nil {
			out.Failed++
			s.log.ErrorContext(ctx, "a gitlab project token could not be renewed; the next pass after the lease retries",
				"repository_id", r.Id, "error", err)
			continue
		}
		out.Renewed++
	}
	return out, nil
}

func (s *Service) markTokenLost(ctx context.Context, org, repo, project uuid.UUID) {
	ctx = context.WithoutCancel(ctx)
	n, err := s.queries().MarkGitLabTokenLost(ctx, sqlc.MarkGitLabTokenLostParams{ID: repo, OrganizationID: org, Now: s.now()})
	if err != nil {
		s.log.ErrorContext(ctx, "a lost gitlab project token could not be marked; the next failure retries", "repository_id", repo, "error", err)
		return
	}
	if n == 0 {
		return
	}
	s.log.WarnContext(ctx, "gitlab refused the project token; commit statuses and the head check are off until the repository is linked again",
		"repository_id", repo)
	err = s.bus.Publish(ctx, eventbus.Event{Name: eventbus.ProjectRepositoryAccessLost, Payload: eventbus.Audited{
		OrganizationIDs: []uuid.UUID{org}, TargetType: targetProject, TargetID: project.String(), Data: map[string]string{"Provider": models.ProviderGitLab},
	}})
	if err != nil {
		s.log.ErrorContext(ctx, "the lost-token audit event could not be published", "repository_id", repo, "error", err)
	}
}

func unusable(err error) bool {
	status := statusOf(err)
	return status == http.StatusUnauthorized || status == http.StatusForbidden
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
	if unusable(err) {
		s.markTokenLost(ctx, org, r.Id, r.ProjectId)
		return err
	}
	if err != nil {
		return err
	}
	if created.Token == "" {
		s.markTokenLost(ctx, org, r.Id, r.ProjectId)
		return errors.New("gitlab answered the rotation without a token")
	}
	if err := s.storeRotated(ctx, r, created.Token, &expires, now); err != nil {
		s.markTokenLost(ctx, org, r.Id, r.ProjectId)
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

func (s *Service) projectTokenRevoker(ctx context.Context, org, project uuid.UUID) func() {
	none := func() {}
	row, err := s.queries().GetRepositoryByProject(ctx, sqlc.GetRepositoryByProjectParams{ProjectID: project, OrganizationID: org})
	if err != nil || row.Provider != models.ProviderGitLab {
		return none
	}
	access, err := s.gitlabAccessFor(ctx, models.Repository{ID: row.Id, OrganizationID: org})
	if err != nil {
		return none
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
		defer cancel()
		s.logUndo(ctx, s.gitlab.revokeSelf(ctx, access.base, access.token))
	}
}
