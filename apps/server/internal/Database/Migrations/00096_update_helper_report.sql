-- dhow:phase expand
-- +goose Up
ALTER TABLE "UpdateFeedState" ADD COLUMN "ReportedRequestId" TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE "UpdateFeedState" DROP COLUMN "ReportedRequestId";
