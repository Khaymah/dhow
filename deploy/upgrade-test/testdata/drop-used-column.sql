-- dhow:phase contract
-- dhow:floor 0.0.0
-- +goose Up
ALTER TABLE "RunnerRegistrationTokens" DROP COLUMN "MaxUses";

-- +goose Down
ALTER TABLE "RunnerRegistrationTokens" ADD COLUMN "MaxUses" integer NOT NULL DEFAULT 1;
