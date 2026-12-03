-- dhow:phase contract
-- dhow:floor 99.0.0
-- +goose Up
ALTER TABLE "RunnerRegistrationTokens" DROP COLUMN "MaxUses";
UPDATE "Instance" SET "SchemaFloor" = '99.0.0' WHERE "Id" = 1;

-- +goose Down
ALTER TABLE "RunnerRegistrationTokens" ADD COLUMN "MaxUses" integer NOT NULL DEFAULT 1;
