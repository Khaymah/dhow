-- name: ListGitLabApplications :many
SELECT "Id", "BaseUrl", "ClientId", "CreatedAt", "UpdatedAt"
FROM "GitLabApplications"
WHERE NOT "IsDeleted"
ORDER BY "BaseUrl";

-- name: GetGitLabApplication :one
SELECT "Id", "BaseUrl", "ClientId", "ClientSecretSealed", "CreatedAt", "UpdatedAt"
FROM "GitLabApplications"
WHERE "BaseUrl" = @base_url AND NOT "IsDeleted";

-- name: LockGitLabApplication :one
SELECT "Id"
FROM "GitLabApplications"
WHERE "BaseUrl" = @base_url AND NOT "IsDeleted"
FOR UPDATE;

-- name: InsertGitLabApplication :one
INSERT INTO "GitLabApplications" ("Id", "BaseUrl", "ClientId", "ClientSecretSealed", "CreatedByUserId", "CreatedAt", "UpdatedAt")
VALUES (@id, @base_url, @client_id, @client_secret_sealed, @created_by_user_id, @now, @now)
RETURNING "Id", "BaseUrl", "ClientId", "CreatedAt", "UpdatedAt";

-- name: UpdateGitLabApplication :one
UPDATE "GitLabApplications"
SET "ClientId" = @client_id, "ClientSecretSealed" = @client_secret_sealed, "UpdatedAt" = @now
WHERE "Id" = @id AND NOT "IsDeleted"
RETURNING "Id", "BaseUrl", "ClientId", "CreatedAt", "UpdatedAt";

-- name: RemoveGitLabApplication :one
UPDATE "GitLabApplications"
SET "IsDeleted" = true, "ClientSecretSealed" = NULL, "UpdatedAt" = @now
WHERE "Id" = @id AND NOT "IsDeleted"
RETURNING "BaseUrl";

-- name: InsertGitLabFlow :one
INSERT INTO "GitSetupFlows" (
    "Kind", "StateHash", "UserId", "OrganizationId", "ProjectId", "BaseUrl", "RemoteProject", "ExpiresAt", "CreatedAt", "UpdatedAt"
)
VALUES ('gitlab_oauth', @state_hash, @user_id, @organization_id, @project_id, @base_url, @remote_project, @expires_at, @now, @now)
RETURNING "Id";

-- name: TakeGitLabFlow :one
UPDATE "GitSetupFlows"
SET "ConsumedAt" = @now::timestamptz, "UpdatedAt" = @now::timestamptz
WHERE "StateHash" = @state_hash AND "Kind" = 'gitlab_oauth' AND "UserId" = @user_id AND "OrganizationId" = @organization_id
  AND "ProjectId" = @project_id AND "ConsumedAt" IS NULL AND "ExpiresAt" > @now::timestamptz AND NOT "IsDeleted"
RETURNING "Id", "BaseUrl", "RemoteProject";

-- name: ExpireGitLabFlows :execrows
UPDATE "GitSetupFlows"
SET "IsDeleted" = true, "UpdatedAt" = @now::timestamptz
WHERE "Kind" = 'gitlab_oauth' AND NOT "IsDeleted" AND ("ExpiresAt" < @before::timestamptz OR "ConsumedAt" IS NOT NULL);

-- name: UpsertGitLabConnection :one
INSERT INTO "GitConnections" ("OrganizationId", "Provider", "BaseUrl", "CreatedByUserId", "CreatedAt", "UpdatedAt")
VALUES (@organization_id, 'gitlab', @base_url, @created_by_user_id, @now, @now)
ON CONFLICT ("OrganizationId", "BaseUrl") WHERE "Provider" = 'gitlab' AND NOT "IsDeleted" DO UPDATE
SET "UpdatedAt" = EXCLUDED."UpdatedAt"
RETURNING "Id";

-- name: InsertGitLabRepository :one
INSERT INTO "Repositories" (
    "Id", "OrganizationId", "ProjectId", "Provider", "ConnectionId", "ExternalId", "FullName", "CloneUrl", "Transport", "DefaultBranch",
    "PendingHostKey", "PendingHostKeyFetchedAt", "DeployKeyPublic", "DeployKeySealed", "WebhookSecretSealed", "HookId", "SetupMode",
    "ApiTokenSealed", "ApiTokenExpiresAt", "CreatedByUserId", "CreatedAt", "UpdatedAt"
)
VALUES (
    @id, @organization_id, @project_id, 'gitlab', @connection_id, sqlc.narg(external_id), @full_name, @clone_url, 'ssh', @default_branch,
    @pending_host_key, @now::timestamptz, @deploy_key_public, @deploy_key_sealed, @webhook_secret_sealed, @hook_id, @setup_mode,
    sqlc.narg(api_token_sealed), sqlc.narg(api_token_expires_at), @created_by_user_id, @now::timestamptz, @now::timestamptz
)
RETURNING *;

-- name: GetGitLabRepository :one
SELECT sqlc.embed(r), c."BaseUrl" AS "BaseUrl"
FROM "Repositories" r
JOIN "GitConnections" c ON c."Id" = r."ConnectionId" AND c."OrganizationId" = r."OrganizationId"
WHERE r."Id" = @id AND r."OrganizationId" = @organization_id AND r."Provider" = 'gitlab' AND NOT r."IsDeleted" AND NOT c."IsDeleted";

-- name: ClaimGitLabToken :one
UPDATE "Repositories" r
SET "ApiTokenRenewingUntil" = @lease_until::timestamptz
WHERE r."Id" = (
    SELECT x."Id" FROM "Repositories" x
    WHERE x."Provider" = 'gitlab' AND x."ApiTokenSealed" IS NOT NULL AND x."ApiTokenLostAt" IS NULL
      AND x."ApiTokenRenewalUnsupportedAt" IS NULL
      AND x."ApiTokenExpiresAt" < @before::timestamptz
      AND (x."ApiTokenRenewingUntil" IS NULL OR x."ApiTokenRenewingUntil" < @now::timestamptz)
      AND NOT x."IsDeleted"
    ORDER BY x."ApiTokenExpiresAt"
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING r."Id", r."OrganizationId", r."ProjectId";

-- name: MarkGitLabTokenLost :execrows
UPDATE "Repositories"
SET "ApiTokenLostAt" = @now::timestamptz, "ApiTokenRenewingUntil" = NULL, "UpdatedAt" = @now::timestamptz
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "ApiTokenSealed" = @seen AND "ApiTokenLostAt" IS NULL AND NOT "IsDeleted";

-- name: MarkGitLabRenewalUnsupported :execrows
UPDATE "Repositories"
SET "ApiTokenRenewalUnsupportedAt" = @now::timestamptz, "ApiTokenRenewingUntil" = NULL, "UpdatedAt" = @now::timestamptz
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "ApiTokenSealed" = @seen AND "ApiTokenLostAt" IS NULL
  AND "ApiTokenRenewalUnsupportedAt" IS NULL AND NOT "IsDeleted";

-- name: ReplaceGitLabToken :execrows
UPDATE "Repositories"
SET "ApiTokenSealed" = @sealed, "ApiTokenExpiresAt" = @expires_at, "ApiTokenRenewingUntil" = NULL, "ApiTokenRenewalUnsupportedAt" = NULL, "UpdatedAt" = @now
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "ApiTokenSealed" = @old AND NOT "IsDeleted";

-- name: MarkRepositoryStatusRefused :execrows
UPDATE "Repositories"
SET "StatusRefusedAt" = @now::timestamptz, "UpdatedAt" = @now::timestamptz
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "StatusRefusedAt" IS NULL AND NOT "IsDeleted";

-- name: ClearRepositoryStatusRefused :execrows
UPDATE "Repositories"
SET "StatusRefusedAt" = NULL, "UpdatedAt" = @now::timestamptz
WHERE "Id" = @id AND "OrganizationId" = @organization_id AND "StatusRefusedAt" IS NOT NULL AND NOT "IsDeleted";
