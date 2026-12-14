-- name: CreateLogExport :one
INSERT INTO "JobLogExports" ("OrganizationId", "JobId", "AttemptId", "UserId", "LastSeq")
VALUES (@organization_id, @job_id, @attempt_id, @user_id, @last_seq)
ON CONFLICT ("UserId", "AttemptId") WHERE "State" = 'preparing' AND NOT "IsDeleted" DO NOTHING
RETURNING "Id", "AttemptId", "State", "LastSeq", "Bytes", "ExpiresAt", "CreatedAt";

-- name: FindPreparingLogExport :one
SELECT "Id", "AttemptId", "State", "LastSeq", "Bytes", "ExpiresAt", "CreatedAt"
FROM "JobLogExports"
WHERE "OrganizationId" = @organization_id AND "UserId" = @user_id AND "AttemptId" = @attempt_id
  AND "State" = 'preparing' AND NOT "IsDeleted";

-- name: GetLogExport :one
SELECT e."Id", e."AttemptId", e."State", e."LastSeq", e."Bytes", e."ExpiresAt", e."CreatedAt", a."Number" AS "Attempt"
FROM "JobLogExports" e
JOIN "JobAttempts" a ON a."Id" = e."AttemptId"
WHERE e."Id" = @id AND e."OrganizationId" = @organization_id AND e."JobId" = @job_id AND e."UserId" = @user_id
  AND NOT e."IsDeleted";

-- name: MarkLogExportReady :execrows
UPDATE "JobLogExports"
SET "State" = 'ready', "Bytes" = @bytes, "ExpiresAt" = @expires_at, "UpdatedAt" = now()
WHERE "OrganizationId" = @organization_id AND "Id" = @id AND "State" = 'preparing' AND NOT "IsDeleted";

-- name: MarkLogExportFailed :exec
UPDATE "JobLogExports"
SET "State" = 'failed', "UpdatedAt" = now()
WHERE "OrganizationId" = @organization_id AND "Id" = @id AND "State" = 'preparing' AND NOT "IsDeleted";

-- name: FailStaleLogExports :many
UPDATE "JobLogExports"
SET "State" = 'failed', "UpdatedAt" = now()
WHERE "State" = 'preparing' AND NOT "IsDeleted" AND "CreatedAt" < @before
RETURNING "Id";

-- name: ExpireLogExports :many
UPDATE "JobLogExports"
SET "IsDeleted" = true, "UpdatedAt" = now()
WHERE NOT "IsDeleted"
  AND (("State" = 'ready' AND "ExpiresAt" < @now) OR ("State" = 'failed' AND "UpdatedAt" < @failed_before))
RETURNING "Id";

-- name: FindReadyLogExport :one
SELECT "Id", "AttemptId", "State", "LastSeq", "Bytes", "ExpiresAt", "CreatedAt"
FROM "JobLogExports"
WHERE "OrganizationId" = @organization_id AND "UserId" = @user_id AND "AttemptId" = @attempt_id
  AND "LastSeq" = @last_seq AND "State" = 'ready' AND "ExpiresAt" > @now AND NOT "IsDeleted"
ORDER BY "CreatedAt" DESC
LIMIT 1;

-- name: CountLiveLogExports :one
SELECT count(*)::bigint
FROM "JobLogExports"
WHERE "OrganizationId" = @organization_id AND "UserId" = @user_id AND NOT "IsDeleted"
  AND ("State" = 'preparing' OR ("State" = 'ready' AND "ExpiresAt" > @now));

-- name: SumLiveLogExportBytes :one
SELECT COALESCE(sum("Bytes"), 0)::bigint
FROM "JobLogExports"
WHERE "State" = 'ready' AND "ExpiresAt" > @now AND NOT "IsDeleted";
