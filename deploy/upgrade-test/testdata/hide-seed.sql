-- dhow:phase expand
-- +goose Up
UPDATE "Projects" SET "IsDeleted" = true;

-- +goose Down
SELECT 1;
