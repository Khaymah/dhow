-- +goose NO TRANSACTION
-- dhow:phase expand
-- +goose Up
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS "UX_GitConnections_GitLab" ON "GitConnections" ("OrganizationId", "BaseUrl")
    WHERE "Provider" = 'gitlab' AND NOT "IsDeleted";
ALTER TABLE "GitSetupFlows" VALIDATE CONSTRAINT "CK_GitSetupFlows_GitLab";
ALTER TABLE "GitSetupFlows" VALIDATE CONSTRAINT "FK_GitSetupFlows_Project";
ALTER TABLE "Repositories" VALIDATE CONSTRAINT "CK_Repositories_SetupMode";
ALTER TABLE "Repositories" VALIDATE CONSTRAINT "CK_Repositories_ApiToken";
ALTER TABLE "Repositories" VALIDATE CONSTRAINT "CK_Repositories_ApiTokenSealed_Envelope";

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS "UX_GitConnections_GitLab";
