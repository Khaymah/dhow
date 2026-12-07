package sources

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
	"github.com/Khaymah/dhow/internal/gitref"
	"github.com/Khaymah/dhow/internal/gitsource"
)

const fieldExternalID = "ExternalId"

func (s *Service) RepositoryWebhookURL(r models.Repository) string {
	if r.Provider == models.ProviderGitHub {
		return s.GitHubWebhookURL()
	}
	return s.WebhookURLOf(r.Provider, r.HookID)
}

func (s *Service) fetchGitHubRepository(ctx context.Context, org, connection uuid.UUID, external int64) (ghRepository, error) {
	installation, err := s.connectionInstallation(ctx, s.queries(), org, connection)
	if err != nil {
		return ghRepository{}, err
	}
	var found ghRepository
	var ok bool
	err = s.github.withToken(ctx, s, installation, func(token string) error {
		var err error
		found, ok, err = s.github.api.findInstallationRepository(ctx, token, external)
		return err
	})
	if errors.Is(err, ErrRepositoriesTooMany) {
		return ghRepository{}, apperrors.GitHubRepositoriesTooMany()
	}
	if err != nil {
		return ghRepository{}, githubFailure(err, invalid(fieldExternalID))
	}
	if !ok {
		return ghRepository{}, invalid(fieldExternalID)
	}
	return found, nil
}

func (s *Service) linkGitHub(ctx context.Context, p auth.Principal, org, project uuid.UUID, in models.LinkInput) (models.Linked, error) {
	external, err := strconv.ParseInt(in.ExternalID, 10, 64)
	if err != nil || external <= 0 {
		return models.Linked{}, invalid(fieldExternalID)
	}
	if err := activeProject(ctx, s.queries(), org, project); err != nil {
		return models.Linked{}, err
	}
	found, err := s.fetchGitHubRepository(ctx, org, *in.ConnectionID, external)
	if err != nil {
		return models.Linked{}, err
	}
	cloneURL := s.github.api.web + "/" + found.FullName + ".git"
	parsed, err := gitsource.Parse(cloneURL)
	if err != nil || gitref.CheckName(found.DefaultBranch) != nil {
		return models.Linked{}, invalid(fieldExternalID)
	}
	var out models.Linked
	err = dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		if err := activeProject(ctx, q, org, project); err != nil {
			return err
		}
		current, err := q.LockRepositoryByProject(ctx, sqlc.LockRepositoryByProjectParams{ProjectID: project, OrganizationID: org})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			out, err = s.insertGitHub(ctx, q, p.UserID, org, project, *in.ConnectionID, parsed, found)
			return err
		case err != nil:
			return err
		}
		out, err = s.relinkGitHub(ctx, q, current, *in.ConnectionID, parsed, found)
		return err
	})
	if err != nil || !out.Created {
		return out, err
	}
	data := map[string]string{"Host": parsed.Host, "Transport": string(parsed.Transport), "DefaultBranch": found.DefaultBranch}
	return out, s.audit(ctx, p, eventbus.ProjectRepositoryLinked, out.Repository, data)
}

func (s *Service) insertGitHub(
	ctx context.Context, q *sqlc.Queries, actor, org, project, connection uuid.UUID, u gitsource.URL, found ghRepository,
) (models.Linked, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return models.Linked{}, err
	}
	row, err := q.GitHubRepositoryInsert(ctx, sqlc.GitHubRepositoryInsertParams{
		ID: id, OrganizationID: org, ProjectID: project, ConnectionID: &connection, ExternalID: text(strconv.FormatInt(found.ID, 10)),
		FullName: found.FullName, CloneUrl: u.String(), DefaultBranch: found.DefaultBranch, CreatedByUserID: actor, Now: s.now(),
	})
	if err != nil {
		return models.Linked{}, err
	}
	return models.Linked{Repository: s.repositoryOf(row), Created: true}, nil
}

func (s *Service) relinkGitHub(
	ctx context.Context, q *sqlc.Queries, current sqlc.Repository, connection uuid.UUID, u gitsource.URL, found ghRepository,
) (models.Linked, error) {
	same := current.Provider == models.ProviderGitHub && current.ConnectionId != nil && *current.ConnectionId == connection &&
		current.ExternalId.String == strconv.FormatInt(found.ID, 10)
	if !same {
		return models.Linked{}, apperrors.RepositoryAlreadyLinked()
	}
	row := current
	if current.FullName != found.FullName || current.CloneUrl != u.String() || current.DefaultBranch != found.DefaultBranch {
		var err error
		row, err = q.GitHubRepositoryRename(ctx, sqlc.GitHubRepositoryRenameParams{
			ID: current.Id, OrganizationID: current.OrganizationId, FullName: found.FullName, CloneUrl: u.String(),
			DefaultBranch: found.DefaultBranch, Now: s.now(),
		})
		if err != nil {
			return models.Linked{}, err
		}
	}
	return models.Linked{Repository: s.repositoryOf(row)}, nil
}

func (s *Service) connectionStateOf(ctx context.Context, row sqlc.Repository) (string, error) {
	if row.Provider != models.ProviderGitHub {
		return models.StateReady, nil
	}
	access, err := s.queries().GitHubAccessByRepository(ctx, sqlc.GitHubAccessByRepositoryParams{ID: row.Id, OrganizationID: row.OrganizationId})
	if err != nil {
		return "", err
	}
	switch {
	case access.ConnectionDeleted || access.ConnectionState == models.ConnectionRevoked:
		return models.StateConnectionRevoked, nil
	case access.ConnectionState == models.ConnectionSuspended:
		return models.StateConnectionSuspended, nil
	default:
		return models.StateReady, nil
	}
}
