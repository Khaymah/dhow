-- dhow:phase expand
-- +goose Up
CREATE TABLE "JobLogExports" (
    "Id"             uuid        PRIMARY KEY DEFAULT uuidv7(),
    "CreatedAt"      timestamptz NOT NULL DEFAULT now(),
    "UpdatedAt"      timestamptz NOT NULL DEFAULT now(),
    "IsDeleted"      boolean     NOT NULL DEFAULT false,
    "OrganizationId" uuid        NOT NULL REFERENCES "Organizations" ("Id"),
    "JobId"          uuid        NOT NULL REFERENCES "Jobs" ("Id"),
    "AttemptId"      uuid        NOT NULL REFERENCES "JobAttempts" ("Id"),
    "UserId"         uuid        NOT NULL REFERENCES "Users" ("Id"),
    "State"          TEXT        NOT NULL DEFAULT 'preparing' CHECK ("State" IN ('preparing', 'ready', 'failed')),
    "LastSeq"        bigint      NOT NULL CHECK ("LastSeq" >= 0),
    "Bytes"          bigint      CHECK ("Bytes" >= 0),
    "ExpiresAt"      timestamptz
);

CREATE UNIQUE INDEX "UX_JobLogExports_Preparing" ON "JobLogExports" ("UserId", "AttemptId")
    WHERE "State" = 'preparing' AND NOT "IsDeleted";

CREATE INDEX "IX_JobLogExports_Sweep" ON "JobLogExports" ("State", "CreatedAt")
    WHERE NOT "IsDeleted";

-- +goose Down
DROP TABLE "JobLogExports";
