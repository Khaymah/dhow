-- dhow:phase expand
-- +goose Up
CREATE TABLE "GitLabApplications" (
    "Id"                 uuid PRIMARY KEY DEFAULT uuidv7(),
    "CreatedAt"          timestamptz NOT NULL DEFAULT now(),
    "UpdatedAt"          timestamptz NOT NULL DEFAULT now(),
    "IsDeleted"          boolean NOT NULL DEFAULT false,
    "BaseUrl"            TEXT NOT NULL CHECK (char_length("BaseUrl") BETWEEN 1 AND 2048),
    "ClientId"           TEXT NOT NULL CHECK (char_length("ClientId") BETWEEN 1 AND 512),
    "ClientSecretSealed" bytea CHECK (octet_length("ClientSecretSealed") BETWEEN 1 AND 2048 AND get_byte("ClientSecretSealed", 0) = 3),
    "CreatedByUserId"    uuid NOT NULL REFERENCES "Users" ("Id"),
    CHECK ("IsDeleted" OR "ClientSecretSealed" IS NOT NULL)
);

CREATE UNIQUE INDEX "UX_GitLabApplications_BaseUrl" ON "GitLabApplications" ("BaseUrl") WHERE NOT "IsDeleted";

-- +goose Down
DROP TABLE "GitLabApplications";
