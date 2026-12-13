-- dhow:phase expand
-- +goose Up
ALTER TABLE "Repositories" ADD COLUMN "StatusRefusedAt" timestamptz;

-- +goose Down
ALTER TABLE "Repositories" DROP COLUMN "StatusRefusedAt";
