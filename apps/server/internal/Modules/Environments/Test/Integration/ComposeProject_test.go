package integration_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

const beforeComposeProject = 83

func seedLegacyTarget(t *testing.T, env *apptest.Env, project, environment uuid.UUID, name, kind, projectName, host string, port int, path string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var target uuid.UUID
	settings := `{"Compose":{"ProjectName":"` + projectName + `","ComposeFile":"compose.yaml"}}`
	require.NoError(t, env.Pool.QueryRow(ctx,
		`INSERT INTO "DeployTargets" ("OrganizationId", "ProjectId", "EnvironmentId", "Name", "Kind", "Username", "DeployPath", "Settings", "CreatedByUserId")
		 SELECT p."OrganizationId", p."Id", $2, $3, $4, 'deploy', $5, $6::jsonb, p."CreatedByUserId" FROM "Projects" p WHERE p."Id" = $1
		 RETURNING "Id"`, project, environment, name, kind, path, settings).Scan(&target))
	_, err := env.Pool.Exec(ctx,
		`INSERT INTO "DeployTargetHosts" ("OrganizationId", "TargetId", "Position", "Host", "Port", "DeployPath")
		 SELECT "OrganizationId", "Id", 1, $2, $3, "DeployPath" FROM "DeployTargets" WHERE "Id" = $1`, target, host, port)
	require.NoError(t, err)
	return target
}

func projectOf(t *testing.T, env *apptest.Env, target uuid.UUID) *string {
	t.Helper()
	var out *string
	require.NoError(t, env.Pool.QueryRow(context.Background(),
		`SELECT "ComposeProject" FROM "DeployTargetHosts" WHERE "TargetId" = $1`, target).Scan(&out))
	return out
}

func TestTheComposeProjectMigrationKeepsTheOldestDuplicateAndLeavesTheRestUnenforced(t *testing.T) {
	env := apptest.New(t)
	owner, d := env.SetupAndLogin()
	org := env.OrganizationID(d.OrgSlug)
	project := env.SeedProject(org, uuid.MustParse(owner.UserID))
	production := env.SeedEnvironment(project, "production")
	staging := env.SeedEnvironment(project, "staging")
	ctx := context.Background()

	m, err := migrations.NewMigrator(env.Pool, migrations.Binary{})
	require.NoError(t, err)
	defer func() { require.NoError(t, m.Close()) }()
	require.NoError(t, m.DownTo(ctx, beforeComposeProject))

	oldest := seedLegacyTarget(t, env, project, production, "web", "compose", "web", "deploy.example.com", 22, "/srv/a")
	newer := seedLegacyTarget(t, env, project, staging, "web", "compose", "web", "deploy.example.com", 22, "/srv/b")
	elsewhere := seedLegacyTarget(t, env, project, staging, "api", "compose", "web", "deploy.example.com", 2222, "/srv/c")
	ssh := seedLegacyTarget(t, env, project, staging, "site", "ssh", "web", "deploy.example.com", 22, "/srv/d")

	_, err = m.Up(ctx)
	require.NoError(t, err, "duplicates that already exist do not stop the migration")

	require.NotNil(t, projectOf(t, env, oldest))
	assert.Equal(t, "web", *projectOf(t, env, oldest))
	assert.Nil(t, projectOf(t, env, newer), "the later duplicate is left out of the index")
	require.NotNil(t, projectOf(t, env, elsewhere))
	assert.Nil(t, projectOf(t, env, ssh), "an ssh target never holds a project")

	rows, err := sqlc.New(env.Pool).ListUnenforcedComposeProjects(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, newer, rows[0].TargetID)
	assert.Equal(t, "web", rows[0].Project)
	assert.Equal(t, org, rows[0].OrganizationID)

	var logged bytes.Buffer
	assert.Equal(t, 1, app.ReportComposeProjectDuplicates(ctx, sqlc.New(env.Pool), slog.New(slog.NewJSONHandler(&logged, nil))))
	assert.Contains(t, logged.String(), newer.String())
	assert.NotContains(t, logged.String(), oldest.String())

	_, err = env.Pool.Exec(ctx, `UPDATE "DeployTargetHosts" SET "ComposeProject" = 'web' WHERE "TargetId" = $1`, newer)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	assert.Equal(t, uniqueViolation, pgErr.Code)
	assert.Equal(t, "UX_DeployTargetHosts_Compose_Project", pgErr.ConstraintName)
}

func TestTheComposeProjectIndexIgnoresRemovedHostsAndOtherOrganizations(t *testing.T) {
	env := apptest.New(t)
	owner, d := env.SetupAndLogin()
	org := env.OrganizationID(d.OrgSlug)
	project := env.SeedProject(org, uuid.MustParse(owner.UserID))
	production := env.SeedEnvironment(project, "production")
	ctx := context.Background()

	first := seedLegacyTarget(t, env, project, production, "web", "compose", "web", "deploy.example.com", 22, "/srv/a")
	_, err := env.Pool.Exec(ctx, `UPDATE "DeployTargetHosts" SET "ComposeProject" = 'web' WHERE "TargetId" = $1`, first)
	require.NoError(t, err)
	_, err = env.Pool.Exec(ctx, `UPDATE "DeployTargetHosts" SET "IsDeleted" = true WHERE "TargetId" = $1`, first)
	require.NoError(t, err)

	second := seedLegacyTarget(t, env, project, production, "web2", "compose", "web", "deploy.example.com", 22, "/srv/b")
	_, err = env.Pool.Exec(ctx, `UPDATE "DeployTargetHosts" SET "ComposeProject" = 'web' WHERE "TargetId" = $1`, second)
	require.NoError(t, err, "a removed host does not hold the project")
}
