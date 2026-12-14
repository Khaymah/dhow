-- name: TryRetentionLock :one
SELECT pg_try_advisory_lock(@lock_key::bigint) AS "Locked";

-- name: ReleaseRetentionLock :one
SELECT pg_advisory_unlock(@lock_key::bigint) AS "Released";

-- name: RetentionClock :one
SELECT now()::timestamptz AS "Now";

-- name: PurgeLoginThrottles :execrows
DELETE FROM "LoginThrottles"
WHERE "Id" IN (
    SELECT t."Id" FROM "LoginThrottles" t
    WHERE t."LastFailureAt" < @before AND t."UpdatedAt" < @before AND (t."LockedUntil" IS NULL OR t."LockedUntil" < @before)
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: PurgeRunnerThrottles :execrows
DELETE FROM "RunnerThrottles"
WHERE "Id" IN (
    SELECT t."Id" FROM "RunnerThrottles" t
    WHERE t."LastFailureAt" < @before AND t."UpdatedAt" < @before AND (t."LockedUntil" IS NULL OR t."LockedUntil" < @before)
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: PurgeAuthChallenges :execrows
DELETE FROM "AuthChallenges"
WHERE "Id" IN (
    SELECT c."Id" FROM "AuthChallenges" c
    WHERE c."ExpiresAt" < @before
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: PurgeOidcFlows :execrows
DELETE FROM "OidcFlows"
WHERE "Id" IN (
    SELECT f."Id" FROM "OidcFlows" f
    WHERE f."ExpiresAt" < @before
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: PurgeInvitations :execrows
DELETE FROM "Invitations"
WHERE "Id" IN (
    SELECT i."Id" FROM "Invitations" i
    WHERE i."AcceptedAt" IS NULL AND LEAST(i."ExpiresAt", i."RevokedAt") < @before
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: PurgeSetupTokens :execrows
DELETE FROM "SetupTokens"
WHERE "Id" IN (
    SELECT s."Id" FROM "SetupTokens" s
    WHERE s."ExpiresAt" < @before
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: PurgeRateLimits :execrows
DELETE FROM "RateLimits"
WHERE "Id" IN (
    SELECT r."Id" FROM "RateLimits" r
    WHERE r."ExpiresAt" < @before
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: EraseExpiredSecretVersions :execrows
UPDATE "SecretVersions"
SET "ValueSealed" = NULL, "ErasedAt" = now(), "UpdatedAt" = now()
WHERE "Id" IN (
    SELECT v."Id" FROM "SecretVersions" v
    WHERE v."ValueSealed" IS NOT NULL AND v."SupersededAt" IS NOT NULL AND v."SupersededAt" < @before::timestamptz
    ORDER BY v."SupersededAt"
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: PurgeNotificationOutbox :execrows
DELETE FROM "NotificationOutbox"
WHERE "Id" IN (
    SELECT o."Id" FROM "NotificationOutbox" o
    WHERE o."State" IN ('sent', 'dead') AND o."UpdatedAt" < @before
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: ListAuditChainsDue :many
SELECT c."OrganizationId"
FROM (SELECT NULL::uuid AS "OrganizationId" UNION ALL SELECT o."Id" FROM "Organizations" o) c
WHERE (
    SELECT e."CreatedAt" FROM "AuditEvents" e
    WHERE e."OrganizationId" = c."OrganizationId" OR (c."OrganizationId" IS NULL AND e."OrganizationId" IS NULL)
    ORDER BY e."Seq"
    LIMIT 1
) < @before::timestamptz;

-- name: EnableAuditPurge :exec
SELECT set_config('dhow.audit_purge', 'on', true);

-- name: NextAuditPurgeBatch :one
WITH head AS (
    SELECT e."Seq", e."Hash", e."CreatedAt" FROM "AuditEvents" e
    WHERE e."OrganizationId" = sqlc.narg(organization_id)::uuid OR (sqlc.narg(organization_id)::uuid IS NULL AND e."OrganizationId" IS NULL)
    ORDER BY e."Seq"
    LIMIT @batch
), eligible AS (
    SELECT h."Seq", h."Hash", h."CreatedAt" FROM head h
    WHERE h."CreatedAt" < @before::timestamptz
      AND h."Seq" < COALESCE((SELECT min(x."Seq") FROM head x WHERE x."CreatedAt" >= @before::timestamptz), 9223372036854775807)
)
SELECT g."Seq" AS "LastSeq", g."Hash" AS "LastHash", g."CreatedAt" AS "LastCreatedAt", g."Pruned"::bigint AS "Pruned"
FROM (SELECT l."Seq", l."Hash", l."CreatedAt", count(*) OVER () AS "Pruned" FROM eligible l) g
ORDER BY g."Seq" DESC
LIMIT 1;

-- name: UpsertAuditAnchor :exec
INSERT INTO "AuditAnchors" ("ChainKey", "OrganizationId", "LastSeq", "LastHash", "PrunedCount", "PrunedThrough", "MacKeyVersion", "Mac")
VALUES (@chain_key, sqlc.narg(organization_id), @last_seq, @last_hash, @pruned_total, @pruned_through, @mac_key_version, @mac)
ON CONFLICT ("ChainKey") DO UPDATE
SET "LastSeq" = EXCLUDED."LastSeq", "LastHash" = EXCLUDED."LastHash",
    "PrunedCount" = EXCLUDED."PrunedCount", "PrunedThrough" = EXCLUDED."PrunedThrough",
    "MacKeyVersion" = EXCLUDED."MacKeyVersion", "Mac" = EXCLUDED."Mac", "UpdatedAt" = now();

-- name: ListAuditAnchorsOnOtherKeys :many
SELECT "ChainKey"
FROM "AuditAnchors"
WHERE "MacKeyVersion" IS NOT NULL AND "MacKeyVersion" <> @active_version::integer
ORDER BY "ChainKey";

-- name: SignAuditAnchor :execrows
UPDATE "AuditAnchors"
SET "MacKeyVersion" = @mac_key_version, "Mac" = @mac, "UpdatedAt" = now()
WHERE "ChainKey" = @chain_key AND "LastSeq" = @last_seq AND "LastHash" = @last_hash AND "PrunedCount" = @pruned_total;

-- name: PurgeAuditEvents :execrows
DELETE FROM "AuditEvents" e
WHERE (e."OrganizationId" = sqlc.narg(organization_id)::uuid OR (sqlc.narg(organization_id)::uuid IS NULL AND e."OrganizationId" IS NULL))
  AND e."Seq" <= @last_seq;
