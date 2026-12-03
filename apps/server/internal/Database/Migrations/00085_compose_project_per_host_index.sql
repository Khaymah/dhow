-- +goose NO TRANSACTION
-- dhow:phase expand
-- +goose Up
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS "UX_DeployTargetHosts_Compose_Project"
    ON "DeployTargetHosts" ("OrganizationId", "Host", "Port", "ComposeProject")
    WHERE NOT "IsDeleted" AND "ComposeProject" IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS "UX_DeployTargetHosts_Compose_Project";
