-- dhow:phase expand
-- +goose Up
ALTER TABLE "GitSetupFlows" ADD COLUMN "ProjectId" uuid;
ALTER TABLE "GitSetupFlows" ADD COLUMN "BaseUrl" TEXT;
ALTER TABLE "GitSetupFlows" ADD COLUMN "RemoteProject" TEXT;
ALTER TABLE "GitSetupFlows" ADD CONSTRAINT "CK_GitSetupFlows_GitLab"
    CHECK ("Kind" <> 'gitlab_oauth' OR ("ProjectId" IS NOT NULL AND "OrganizationId" IS NOT NULL
           AND char_length("BaseUrl") BETWEEN 1 AND 2048 AND char_length("RemoteProject") BETWEEN 1 AND 512)) NOT VALID;
ALTER TABLE "GitSetupFlows" ADD CONSTRAINT "FK_GitSetupFlows_Project"
    FOREIGN KEY ("ProjectId", "OrganizationId") REFERENCES "Projects" ("Id", "OrganizationId") NOT VALID;

ALTER TABLE "Repositories" ADD COLUMN "SetupMode" TEXT;
ALTER TABLE "Repositories" ADD COLUMN "ApiTokenSealed" bytea;
ALTER TABLE "Repositories" ADD COLUMN "ApiTokenExpiresAt" timestamptz;
ALTER TABLE "Repositories" ADD COLUMN "ApiTokenRenewingUntil" timestamptz;
ALTER TABLE "Repositories" ADD COLUMN "ApiTokenLostAt" timestamptz;
ALTER TABLE "WebhookDeliveries" ADD COLUMN "Note" TEXT CHECK ("Note" ~ '^[a-z_]{1,32}$');
ALTER TABLE "Repositories" ADD CONSTRAINT "CK_Repositories_SetupMode"
    CHECK ("SetupMode" IS NULL OR ("Provider" = 'gitlab' AND "SetupMode" IN ('oauth', 'manual'))) NOT VALID;
ALTER TABLE "Repositories" ADD CONSTRAINT "CK_Repositories_ApiToken"
    CHECK (("ApiTokenSealed" IS NULL) = ("ApiTokenExpiresAt" IS NULL)
           AND ("ApiTokenSealed" IS NULL OR ("Provider" = 'gitlab' AND octet_length("ApiTokenSealed") <= 4096))) NOT VALID;
ALTER TABLE "Repositories" ADD CONSTRAINT "CK_Repositories_ApiTokenSealed_Envelope"
    CHECK ("ApiTokenSealed" IS NULL OR (octet_length("ApiTokenSealed") >= 1 AND get_byte("ApiTokenSealed", 0) = 3)) NOT VALID;

-- +goose Down
ALTER TABLE "Repositories" DROP CONSTRAINT "CK_Repositories_ApiTokenSealed_Envelope";
ALTER TABLE "Repositories" DROP CONSTRAINT "CK_Repositories_ApiToken";
ALTER TABLE "Repositories" DROP CONSTRAINT "CK_Repositories_SetupMode";
ALTER TABLE "WebhookDeliveries" DROP COLUMN "Note";
ALTER TABLE "Repositories" DROP COLUMN "ApiTokenLostAt";
ALTER TABLE "Repositories" DROP COLUMN "ApiTokenRenewingUntil";
ALTER TABLE "Repositories" DROP COLUMN "ApiTokenExpiresAt";
ALTER TABLE "Repositories" DROP COLUMN "ApiTokenSealed";
ALTER TABLE "Repositories" DROP COLUMN "SetupMode";
ALTER TABLE "GitSetupFlows" DROP CONSTRAINT "FK_GitSetupFlows_Project";
ALTER TABLE "GitSetupFlows" DROP CONSTRAINT "CK_GitSetupFlows_GitLab";
ALTER TABLE "GitSetupFlows" DROP COLUMN "RemoteProject";
ALTER TABLE "GitSetupFlows" DROP COLUMN "BaseUrl";
ALTER TABLE "GitSetupFlows" DROP COLUMN "ProjectId";
