package app_test

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
)

func seedGitConnection(env *apptest.Env, org uuid.UUID) uuid.UUID {
	env.T.Helper()
	var id uuid.UUID
	require.NoError(env.T, env.Pool.QueryRow(context.Background(),
		`INSERT INTO "GitConnections" ("OrganizationId", "Provider", "InstallationId", "AccountLogin", "CreatedByUserId")
		 SELECT $1, 'github', floor(random() * 1000000000000)::bigint + 1, 'route-table',
		        (SELECT m."UserId" FROM "Memberships" m WHERE m."OrganizationId" = $1 AND m."Role" = 'owner' AND NOT m."IsDeleted" LIMIT 1)
		 RETURNING "Id"`, org).Scan(&id))
	return id
}

func gitConnectionsPath(env *apptest.Env, path string, org uuid.UUID) string {
	if !strings.Contains(path, "{connectionId}") {
		return path
	}
	return strings.ReplaceAll(path, "{connectionId}", seedGitConnection(env, org).String())
}

func gitBody(env *apptest.Env, rule policy.Rule) any {
	switch rule.Method + " " + rule.Path {
	case "POST /instance/git-providers/github/manifest":
		return map[string]string{"Name": "rt-" + randomSuffix(env.T)}
	case "POST /instance/git-providers/github/manifest-callback":
		return map[string]string{"Code": "route-table-code", "State": "route-table-state"}
	case "POST /organizations/{id}/git-connections/github/install-callback":
		return map[string]any{"InstallationId": 1, "Code": "route-table-code", "State": "route-table-state"}
	default:
		return ingestBody(env, rule)
	}
}
