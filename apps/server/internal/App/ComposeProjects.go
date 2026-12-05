package app

import (
	"context"
	"log/slog"

	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

func ReportComposeProjectDuplicates(ctx context.Context, q *sqlc.Queries, log *slog.Logger) int {
	rows, err := q.ListUnenforcedComposeProjects(ctx)
	if err != nil {
		log.Warn("could not check the compose project names of the deploy targets", "error", err)
		return 0
	}
	for _, r := range rows {
		log.Warn("a compose target shares its project name with another target on the same server, so they overwrite each other: rename the project of one of them",
			"organization_id", r.OrganizationID, "target_id", r.TargetID, "host", r.Host, "port", r.Port, "project", r.Project)
	}
	return len(rows)
}
