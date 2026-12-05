-- dhow:phase expand
-- +goose Up
CREATE TABLE "UpdateFeedState" (
    "Id"                 uuid        PRIMARY KEY DEFAULT uuidv7(),
    "CreatedAt"          timestamptz NOT NULL DEFAULT now(),
    "UpdatedAt"          timestamptz NOT NULL DEFAULT now(),
    "IsDeleted"          boolean     NOT NULL DEFAULT false,
    "StateSealed"        bytea CHECK (octet_length("StateSealed") <= 131328 AND get_byte("StateSealed", 0) = 3),
    "TimestampExpiresAt" timestamptz,
    "VerifiedAt"         timestamptz,
    "CheckedAt"          timestamptz,
    "NextCheckAt"        timestamptz,
    "LastErrorCode"      TEXT        NOT NULL DEFAULT '' CHECK ("LastErrorCode" ~ '^[A-Z_]{0,40}$'),
    "ClockSkewSeconds"   integer     NOT NULL DEFAULT 0,
    "ClockSkewed"        boolean     NOT NULL DEFAULT false,
    "LatestVersion"      TEXT        NOT NULL DEFAULT '' CHECK (octet_length("LatestVersion") <= 64),
    "LatestRelease"      jsonb       CHECK (octet_length("LatestRelease"::text) <= 131072),
    "NotifiedVersion"    TEXT        NOT NULL DEFAULT '' CHECK (octet_length("NotifiedVersion") <= 64)
);

CREATE UNIQUE INDEX "UX_UpdateFeedState_Single" ON "UpdateFeedState" ((true)) WHERE NOT "IsDeleted";

-- +goose Down
DROP TABLE "UpdateFeedState";
