-- dhow:phase expand
-- +goose Up
CREATE TABLE "GitHubApps" (
    "Id"                  uuid PRIMARY KEY DEFAULT uuidv7(),
    "CreatedAt"           timestamptz NOT NULL DEFAULT now(),
    "UpdatedAt"           timestamptz NOT NULL DEFAULT now(),
    "IsDeleted"           boolean NOT NULL DEFAULT false,
    "AppId"               bigint NOT NULL CHECK ("AppId" > 0),
    "Slug"                TEXT NOT NULL CHECK ("Slug" ~ '^[A-Za-z0-9][A-Za-z0-9-]{0,254}$'),
    "ClientId"            TEXT NOT NULL CHECK (char_length("ClientId") BETWEEN 1 AND 255),
    "PrivateKeySealed"    bytea CHECK (octet_length("PrivateKeySealed") BETWEEN 1 AND 16384 AND get_byte("PrivateKeySealed", 0) = 3),
    "WebhookSecretSealed" bytea CHECK (octet_length("WebhookSecretSealed") BETWEEN 1 AND 1024 AND get_byte("WebhookSecretSealed", 0) = 3),
    "ClientSecretSealed"  bytea CHECK (octet_length("ClientSecretSealed") BETWEEN 1 AND 1024 AND get_byte("ClientSecretSealed", 0) = 3),
    "CreatedByUserId"     uuid NOT NULL REFERENCES "Users" ("Id"),
    CHECK ("IsDeleted" OR ("PrivateKeySealed" IS NOT NULL AND "WebhookSecretSealed" IS NOT NULL AND "ClientSecretSealed" IS NOT NULL))
);

CREATE UNIQUE INDEX "UX_GitHubApps_Active" ON "GitHubApps" ((true)) WHERE NOT "IsDeleted";
CREATE UNIQUE INDEX "UX_GitHubApps_AppId" ON "GitHubApps" ("AppId") WHERE NOT "IsDeleted";

-- +goose Down
DROP TABLE "GitHubApps";
