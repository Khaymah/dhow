-- name: EnsureUpdateFeedState :exec
INSERT INTO "UpdateFeedState" ("Id")
VALUES (uuidv7())
ON CONFLICT DO NOTHING;

-- name: GetUpdateFeedState :one
SELECT "Id", "StateSealed", "TimestampExpiresAt", "VerifiedAt", "CheckedAt", "NextCheckAt", "LastErrorCode", "ClockSkewSeconds",
       "ClockSkewed", "LatestVersion", "LatestRelease", "NotifiedVersion", "StateResetAt"
FROM "UpdateFeedState"
WHERE NOT "IsDeleted";

-- name: SaveVerifiedUpdateFeedState :execrows
UPDATE "UpdateFeedState"
SET "StateSealed" = @state_sealed, "TimestampExpiresAt" = @timestamp_expires_at, "VerifiedAt" = @verified_at,
    "CheckedAt" = @checked_at, "NextCheckAt" = @next_check_at, "LastErrorCode" = '', "ClockSkewSeconds" = @clock_skew_seconds,
    "ClockSkewed" = @clock_skewed, "LatestVersion" = @latest_version, "LatestRelease" = @latest_release, "StateResetAt" = NULL,
    "UpdatedAt" = now()
WHERE NOT "IsDeleted" AND "StateSealed" IS NOT DISTINCT FROM sqlc.narg('old_state_sealed')::bytea;

-- name: MarkUpdateStateReset :exec
UPDATE "UpdateFeedState"
SET "StateResetAt" = @reset_at, "UpdatedAt" = now()
WHERE NOT "IsDeleted" AND "StateResetAt" IS NULL;

-- name: SaveUnchangedUpdateFeedState :exec
UPDATE "UpdateFeedState"
SET "VerifiedAt" = @verified_at, "CheckedAt" = @checked_at, "NextCheckAt" = @next_check_at, "LastErrorCode" = '', "UpdatedAt" = now()
WHERE NOT "IsDeleted";

-- name: SaveFailedUpdateFeedCheck :exec
UPDATE "UpdateFeedState"
SET "CheckedAt" = @checked_at, "NextCheckAt" = @next_check_at, "LastErrorCode" = @error_code, "UpdatedAt" = now()
WHERE NOT "IsDeleted";

-- name: RecordUpdateHelperRequest :exec
INSERT INTO "UpdateHelperRequest" ("RequestId")
VALUES (@request_id)
ON CONFLICT ("RequestId") DO NOTHING;

-- name: DropUpdateHelperRequest :exec
UPDATE "UpdateHelperRequest"
SET "IsDeleted" = true, "UpdatedAt" = now()
WHERE "RequestId" = @request_id AND "ReportedAt" IS NULL;

-- name: ClaimUpdateHelperReport :execrows
UPDATE "UpdateHelperRequest"
SET "ReportedAt" = now(), "UpdatedAt" = now()
WHERE "RequestId" = @request_id AND NOT "IsDeleted" AND "ReportedAt" IS NULL;

-- name: MarkUpdateVersionNotified :exec
UPDATE "UpdateFeedState"
SET "NotifiedVersion" = @version, "UpdatedAt" = now()
WHERE NOT "IsDeleted";

-- name: TryUpdateCheckLock :one
SELECT pg_try_advisory_lock(@lock_key::bigint) AS "Locked";

-- name: ReleaseUpdateCheckLock :one
SELECT pg_advisory_unlock(@lock_key::bigint) AS "Released";

-- name: ListUpdateRecipients :many
SELECT "Id", "Email", "Name", "Locale"
FROM "Users"
WHERE "IsInstanceOwner" AND NOT "IsDeleted" AND NOT "Disabled"
ORDER BY "CreatedAt", "Id"
LIMIT 10;

-- name: ScanUpdateFeedStates :many
SELECT "Id", "StateSealed" AS "Sealed"
FROM "UpdateFeedState"
WHERE "StateSealed" IS NOT NULL AND "Id" > @after::uuid
ORDER BY "Id"
LIMIT @batch
FOR UPDATE SKIP LOCKED;

-- name: ReplaceUpdateFeedStates :execrows
UPDATE "UpdateFeedState" SET "StateSealed" = @sealed WHERE "Id" = @id AND "StateSealed" = @old;

-- name: CountUpdateFeedStatesUnder :one
SELECT count(*)::bigint FROM "UpdateFeedState"
WHERE "StateSealed" IS NOT NULL AND get_byte("StateSealed", 0) = 3 AND substring("StateSealed" FROM 2 FOR 16) = ANY(@data_keys::bytea[]);
