package environments

import (
	"context"

	"github.com/google/uuid"

	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Environments/Models"
)

func (s *Service) checkProject(ctx context.Context, q *sqlc.Queries, org, project uuid.UUID) error {
	proj, err := q.GetEnvironmentProject(ctx, sqlc.GetEnvironmentProjectParams{ProjectID: project, OrganizationID: org})
	if err != nil {
		return notFoundOr(err)
	}
	if proj.State == projectArchived {
		return apperrors.ProjectArchived()
	}
	return nil
}

func (s *Service) checkKeyNameFree(ctx context.Context, q *sqlc.Queries, env models.Environment, name string) error {
	rows, err := q.ListDeployTargets(ctx, sqlc.ListDeployTargetsParams{EnvironmentID: env.ID, OrganizationID: env.OrganizationID})
	if err != nil {
		return err
	}
	derived := KeySecretName(name)
	for _, r := range rows {
		if r.Name != name && KeySecretName(r.Name) == derived {
			return apperrors.TargetDuplicate()
		}
	}
	return nil
}

func (s *Service) validateHostInputs(hosts []models.HostInput) ([]string, []int, error) {
	if len(hosts) < 1 || len(hosts) > models.MaxTargetHosts {
		return nil, nil, apperrors.ValidationFailed(invalid(fieldHosts))
	}
	names, ports := make([]string, 0, len(hosts)), make([]int, 0, len(hosts))
	for i, h := range hosts {
		host, ae := normalizeHost(h.Host, hostField(i, fieldHost))
		if ae != nil {
			return nil, nil, ae
		}
		port := models.DefaultSSHPort
		if h.Port != nil {
			port = *h.Port
		}
		if !validPort(port) {
			return nil, nil, apperrors.ValidationFailed(invalid(hostField(i, fieldPort)))
		}
		for j := range names {
			if names[j] == host && ports[j] == port {
				return nil, nil, apperrors.TargetDuplicate()
			}
		}
		names, ports = append(names, host), append(ports, port)
	}
	return names, ports, nil
}
