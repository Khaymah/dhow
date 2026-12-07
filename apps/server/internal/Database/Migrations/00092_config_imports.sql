-- dhow:phase expand
-- +goose Up
CREATE TABLE "ConfigImports" (
    "Id"         uuid        PRIMARY KEY DEFAULT uuidv7(),
    "CreatedAt"  timestamptz NOT NULL DEFAULT now(),
    "UpdatedAt"  timestamptz NOT NULL DEFAULT now(),
    "IsDeleted"  boolean     NOT NULL DEFAULT false,
    "Name"       TEXT        NOT NULL CHECK ("Name" ~ '^[A-Z][A-Z0-9_]{0,99}$'),
    "ImportedAt" timestamptz NOT NULL DEFAULT now(),
    "Version"    TEXT        NOT NULL DEFAULT '' CHECK (octet_length("Version") <= 64)
);

CREATE UNIQUE INDEX "UX_ConfigImports_Name" ON "ConfigImports" ("Name");

-- +goose Down
DROP TABLE "ConfigImports";
