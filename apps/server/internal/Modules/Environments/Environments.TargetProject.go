package environments

import (
	"cmp"
	"context"
	"slices"
	"strings"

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

func (s *Service) targetHosts(ctx context.Context, q *sqlc.Queries, row sqlc.DeployTarget) ([]sqlc.DeployTargetHost, error) {
	return q.ListDeployTargetHosts(ctx, sqlc.ListDeployTargetHostsParams{OrganizationID: row.OrganizationId, TargetIds: []uuid.UUID{row.Id}})
}

func claimOrder(hosts []sqlc.DeployTargetHost) []sqlc.DeployTargetHost {
	ordered := slices.Clone(hosts)
	slices.SortFunc(ordered, func(a, b sqlc.DeployTargetHost) int {
		return cmp.Or(strings.Compare(a.Host, b.Host), cmp.Compare(a.Port, b.Port))
	})
	return ordered
}

func (s *Service) claimComposeProject(ctx context.Context, q *sqlc.Queries, row sqlc.DeployTarget, settings models.TargetSettings, hosts []sqlc.DeployTargetHost) error {
	project, ok := composeProjectOf(row.Kind, settings)
	if !ok || len(hosts) == 0 {
		return nil
	}
	for _, h := range claimOrder(hosts) {
		taken, err := q.ComposeProjectTaken(ctx, sqlc.ComposeProjectTakenParams{
			OrganizationID: row.OrganizationId, Host: h.Host, Port: h.Port, TargetID: row.Id, Project: project,
		})
		if err != nil {
			return err
		}
		if taken {
			return apperrors.ComposeProjectTaken()
		}
		if err := q.SyncDeployTargetHostProjects(ctx, sqlc.SyncDeployTargetHostProjectsParams{
			HostIds: []uuid.UUID{h.Id}, OrganizationID: row.OrganizationId, ComposeProject: textOf(project), Now: s.now(),
		}); err != nil {
			return asTargetConflict(err)
		}
	}
	return nil
}
