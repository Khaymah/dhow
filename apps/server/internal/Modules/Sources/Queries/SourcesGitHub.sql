-- name: GitHubAppActive :one
SELECT *
FROM "GitHubApps"
WHERE NOT "IsDeleted";

-- name: GitHubAppLockActive :one
SELECT *
FROM "GitHubApps"
WHERE NOT "IsDeleted"
FOR UPDATE;

-- name: GitHubAppInsert :one
INSERT INTO "GitHubApps" (
    "Id", "AppId", "Slug", "ClientId", "PrivateKeySealed", "WebhookSecretSealed", "ClientSecretSealed", "CreatedByUserId",
    "CreatedAt", "UpdatedAt"
)
VALUES (@id, @app_id, @slug, @client_id, @private_key_sealed, @webhook_secret_sealed, @client_secret_sealed, @created_by_user_id, @now, @now)
RETURNING *;

-- name: GitHubAppRemove :one
UPDATE "GitHubApps"
SET "IsDeleted" = true, "PrivateKeySealed" = NULL, "WebhookSecretSealed" = NULL, "ClientSecretSealed" = NULL, "UpdatedAt" = @now
WHERE "Id" = @id AND NOT "IsDeleted"
RETURNING *;

-- name: GitHubRevokeAllConnections :many
UPDATE "GitConnections"
SET "State" = 'revoked', "IsDeleted" = true, "UpdatedAt" = @now
WHERE "Provider" = 'github' AND NOT "IsDeleted"
RETURNING "Id", "OrganizationId", "InstallationId";

-- name: GitHubSetupFlowInsert :exec
INSERT INTO "GitSetupFlows" ("Kind", "StateHash", "UserId", "OrganizationId", "ExpiresAt", "CreatedAt", "UpdatedAt")
VALUES (@kind, @state_hash, @user_id, sqlc.narg(organization_id), @expires_at, @now, @now);

-- name: GitHubSetupFlowConsume :one
UPDATE "GitSetupFlows"
SET "ConsumedAt" = @now::timestamptz, "UpdatedAt" = @now::timestamptz
WHERE "StateHash" = @state_hash AND "Kind" = @kind AND "UserId" = @user_id
  AND "OrganizationId" IS NOT DISTINCT FROM sqlc.narg(organization_id)::uuid
  AND "ConsumedAt" IS NULL AND "ExpiresAt" > @now::timestamptz AND NOT "IsDeleted"
RETURNING "Id";

-- name: GitHubSetupFlowsRetire :execrows
UPDATE "GitSetupFlows"
SET "IsDeleted" = true, "UpdatedAt" = @now::timestamptz
WHERE "Kind" IN ('manifest', 'install') AND NOT "IsDeleted"
  AND ("ConsumedAt" IS NOT NULL OR "ExpiresAt" <= @now::timestamptz);

-- name: GitHubConnectionsList :many
SELECT *
FROM "GitConnections"
WHERE "OrganizationId" = @organization_id AND "Provider" = 'github' AND NOT "IsDeleted"
ORDER BY "CreatedAt", "Id";

-- name: GitHubConnectionGet :one
SELECT *
FROM "GitConnections"
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "Provider" = 'github' AND NOT "IsDeleted";

-- name: GitHubConnectionByInstallation :one
SELECT *
FROM "GitConnections"
WHERE "InstallationId" = @installation_id AND "Provider" = 'github' AND NOT "IsDeleted";

-- name: GitHubConnectionInsert :one
INSERT INTO "GitConnections" ("OrganizationId", "Provider", "InstallationId", "AccountLogin", "CreatedByUserId", "CreatedAt", "UpdatedAt")
VALUES (@organization_id, 'github', @installation_id, @account_login, @created_by_user_id, @now, @now)
ON CONFLICT ("InstallationId") WHERE "Provider" = 'github' AND NOT "IsDeleted" DO NOTHING
RETURNING *;

-- name: GitHubConnectionRevoke :one
UPDATE "GitConnections"
SET "State" = 'revoked', "IsDeleted" = true, "UpdatedAt" = @now
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "Provider" = 'github' AND NOT "IsDeleted"
RETURNING *;

-- name: GitHubConnectionSetState :many
UPDATE "GitConnections"
SET "State" = @state::text, "IsDeleted" = (@state::text = 'revoked'), "UpdatedAt" = @now::timestamptz
WHERE "InstallationId" = @installation_id AND "Provider" = 'github' AND NOT "IsDeleted"
RETURNING *;

-- name: GitHubRepositoryInsert :one
INSERT INTO "Repositories" (
    "Id", "OrganizationId", "ProjectId", "Provider", "ConnectionId", "ExternalId", "FullName", "CloneUrl", "Transport", "DefaultBranch",
    "CreatedByUserId", "CreatedAt", "UpdatedAt"
)
VALUES (
    @id, @organization_id, @project_id, 'github', @connection_id, @external_id, @full_name, @clone_url, 'https', @default_branch,
    @created_by_user_id, @now, @now
)
RETURNING *;

-- name: GitHubRepositoryRename :one
UPDATE "Repositories"
SET "FullName" = @full_name, "CloneUrl" = @clone_url, "DefaultBranch" = @default_branch, "UpdatedAt" = @now
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "Provider" = 'github' AND NOT "IsDeleted"
RETURNING *;

-- name: GitHubRepositoriesByExternal :many
SELECT sqlc.embed(r)
FROM "Repositories" r
JOIN "GitConnections" c ON c."Id" = r."ConnectionId" AND c."OrganizationId" = r."OrganizationId"
WHERE c."InstallationId" = @installation_id AND c."Provider" = 'github' AND c."State" = 'active' AND NOT c."IsDeleted"
  AND r."ExternalId" = @external_id AND r."Provider" = 'github' AND NOT r."IsDeleted"
ORDER BY r."CreatedAt", r."Id";

-- name: GitHubAccessByRepository :one
SELECT r."Id", r."OrganizationId", r."ProjectId", r."FullName", r."CloneUrl", r."ExternalId", r."DefaultBranch",
       c."InstallationId", c."State" AS "ConnectionState", c."IsDeleted" AS "ConnectionDeleted"
FROM "Repositories" r
JOIN "GitConnections" c ON c."Id" = r."ConnectionId" AND c."OrganizationId" = r."OrganizationId"
WHERE r."Id" = @id AND r."OrganizationId" = @organization_id AND r."Provider" = 'github' AND NOT r."IsDeleted";

-- name: GitHubInstallationOfConnection :one
SELECT "InstallationId", "State"
FROM "GitConnections"
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "Provider" = 'github' AND NOT "IsDeleted";
