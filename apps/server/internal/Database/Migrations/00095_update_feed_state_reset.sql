-- dhow:phase expand
-- +goose Up
ALTER TABLE "UpdateFeedState" ADD COLUMN "StateResetAt" timestamptz;

-- +goose Down
ALTER TABLE "UpdateFeedState" DROP COLUMN "StateResetAt";
