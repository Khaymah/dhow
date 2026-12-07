-- dhow:phase expand
-- +goose Up
ALTER TABLE "Repositories" ADD COLUMN "ApiTokenRenewalUnsupportedAt" timestamptz;

-- +goose Down
ALTER TABLE "Repositories" DROP COLUMN "ApiTokenRenewalUnsupportedAt";
