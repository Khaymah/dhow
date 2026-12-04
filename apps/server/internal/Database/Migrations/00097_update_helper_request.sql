-- dhow:phase expand
-- +goose Up
CREATE TABLE "UpdateHelperRequest" (
    "Id"         uuid        PRIMARY KEY DEFAULT uuidv7(),
    "CreatedAt"  timestamptz NOT NULL DEFAULT now(),
    "UpdatedAt"  timestamptz NOT NULL DEFAULT now(),
    "IsDeleted"  boolean     NOT NULL DEFAULT false,
    "RequestId"  TEXT        NOT NULL CHECK ("RequestId" ~ '^[0-9a-f-]{36}$'),
    "ReportedAt" timestamptz
);

CREATE UNIQUE INDEX "UX_UpdateHelperRequest_RequestId" ON "UpdateHelperRequest" ("RequestId");

-- +goose Down
DROP TABLE "UpdateHelperRequest";
