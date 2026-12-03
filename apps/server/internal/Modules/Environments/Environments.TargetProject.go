package environments

import (
	"context"

	"github.com/google/uuid"

	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Environments/Models"
)

const constraintHostProject = "UX_DeployTargetHosts_Compose_Project"

func composeProjectOf(kind string, settings models.TargetSettings) (string, bool) {
	if kind != models.TargetKindCompose || settings.Compose == nil || settings.Compose.ProjectName == "" {
		return "", false
	}
	return settings.Compose.ProjectName, true
}

func projectChanged(kind string, before, after models.TargetSettings) bool {
	was, _ := composeProjectOf(kind, before)
	now, _ := composeProjectOf(kind, after)
	return was != now
}

func rowIDs(hosts []sqlc.DeployTargetHost) []uuid.UUID {
	ids := make([]uuid.UUID, len(hosts))
	for i, h := range hosts {
		ids[i] = h.Id
	}
	return ids
}

func (s *Service) targetHosts(ctx context.Context, q *sqlc.Queries, row sqlc.DeployTarget) ([]sqlc.DeployTargetHost, error) {
	return q.ListDeployTargetHosts(ctx, sqlc.ListDeployTargetHostsParams{OrganizationID: row.OrganizationId, TargetIds: []uuid.UUID{row.Id}})
}

func (s *Service) claimComposeProject(ctx context.Context, q *sqlc.Queries, row sqlc.DeployTarget, settings models.TargetSettings, hosts []sqlc.DeployTargetHost) error {
	project, ok := composeProjectOf(row.Kind, settings)
	if !ok || len(hosts) == 0 {
		return nil
	}
	for _, h := range hosts {
		taken, err := q.ComposeProjectTaken(ctx, sqlc.ComposeProjectTakenParams{
			OrganizationID: row.OrganizationId, Host: h.Host, Port: h.Port, TargetID: row.Id, Project: project,
		})
		if err != nil {
			return err
		}
		if taken {
			return apperrors.ComposeProjectTaken()
		}
	}
	return asTargetConflict(q.SyncDeployTargetHostProjects(ctx, sqlc.SyncDeployTargetHostProjectsParams{
		HostIds: rowIDs(hosts), OrganizationID: row.OrganizationId, ComposeProject: textOf(project), Now: s.now(),
	}))
}
