-- dhow:phase expand
-- +goose Up
ALTER TABLE "DeploymentReleases" ADD COLUMN "ProbeAttempts" integer NOT NULL DEFAULT 0;
ALTER TABLE "DeploymentReleases" ADD COLUMN "ProbedAt" timestamptz;
ALTER TABLE "DeploymentReleases" ADD COLUMN "RollbackRetriedAt" timestamptz;

-- +goose Down
ALTER TABLE "DeploymentReleases" DROP COLUMN "RollbackRetriedAt";
ALTER TABLE "DeploymentReleases" DROP COLUMN "ProbedAt";
ALTER TABLE "DeploymentReleases" DROP COLUMN "ProbeAttempts";
