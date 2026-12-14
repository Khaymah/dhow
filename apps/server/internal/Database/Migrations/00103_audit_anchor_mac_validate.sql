-- +goose NO TRANSACTION
-- dhow:phase expand
-- +goose Up
ALTER TABLE "AuditAnchors" VALIDATE CONSTRAINT "CK_AuditAnchors_Mac";

-- +goose Down
SELECT 1;
