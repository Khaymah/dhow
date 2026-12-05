-- dhow:phase expand
-- +goose Up
ALTER TABLE "GitConnections" ADD COLUMN "AccountLogin" TEXT CHECK (char_length("AccountLogin") BETWEEN 1 AND 255);

-- +goose Down
ALTER TABLE "GitConnections" DROP COLUMN "AccountLogin";
