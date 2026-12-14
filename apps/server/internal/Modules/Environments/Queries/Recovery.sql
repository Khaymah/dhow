-- name: ClaimUnknownReleaseProbes :many
WITH due AS (
    SELECT x."Id"
    FROM "DeploymentReleases" x
    JOIN "DeployTargets" t ON t."Id" = x."TargetId" AND t."OrganizationId" = x."OrganizationId" AND NOT t."IsDeleted"
    JOIN "Environments" e ON e."Id" = t."EnvironmentId" AND e."OrganizationId" = t."OrganizationId" AND NOT e."IsDeleted" AND e."PausedAt" IS NULL
    WHERE x."State" = 'unknown' AND NOT x."IsDeleted"
      AND x."FinishedAt" <= @lock_expired_before
      AND x."ProbeAttempts" < @max_attempts
      AND (x."ProbedAt" IS NULL
           OR (x."ProbedAt" <= @retry_before
               AND NOT EXISTS (SELECT 1
                               FROM "DeploymentHostChecks" c
                               WHERE c."TargetId" = x."TargetId" AND c."OrganizationId" = x."OrganizationId" AND NOT c."IsDeleted"
                                 AND c."CheckedAt" > x."ProbedAt" AND c."Reason" NOT IN ('unreachable', 'locked'))))
      AND NOT EXISTS (SELECT 1
                      FROM "DeploymentReleases" n
                      WHERE n."TargetId" = x."TargetId" AND n."OrganizationId" = x."OrganizationId" AND NOT n."IsDeleted"
                        AND n."Id" <> x."Id" AND n."CreatedAt" > x."CreatedAt")
    ORDER BY x."FinishedAt", x."Id"
    LIMIT @batch
    FOR UPDATE OF x SKIP LOCKED
)
UPDATE "DeploymentReleases" r
SET "ProbeAttempts" = r."ProbeAttempts" + 1, "ProbedAt" = @now, "UpdatedAt" = @now
FROM due, "DeployTargets" t, "Environments" e
WHERE r."Id" = due."Id" AND t."Id" = r."TargetId" AND t."OrganizationId" = r."OrganizationId" AND e."Id" = t."EnvironmentId"
RETURNING r."Id" AS "ReleaseRowId", r."OrganizationId", r."TargetId", r."ReleaseId", r."ProbeAttempts",
          t."ProjectId", t."EnvironmentId", e."Name" AS "EnvironmentName", t."Name" AS "TargetName";

-- name: ClaimRollbackRetries :many
WITH due AS (
    SELECT x."Id"
    FROM "DeploymentReleases" x
    JOIN "Deployments" d ON d."Id" = x."DeploymentId" AND d."OrganizationId" = x."OrganizationId"
    JOIN "PipelineRuns" pr ON pr."Id" = d."RunId" AND pr."OrganizationId" = d."OrganizationId"
    JOIN "DeployTargets" t ON t."Id" = x."TargetId" AND t."OrganizationId" = x."OrganizationId" AND NOT t."IsDeleted" AND t."Kind" = 'ssh'
    JOIN "Environments" e ON e."Id" = t."EnvironmentId" AND e."OrganizationId" = t."OrganizationId" AND NOT e."IsDeleted" AND e."PausedAt" IS NULL
    WHERE x."Kind" = 'rollback' AND x."State" = 'rollback_failed' AND NOT x."IsDeleted"
      AND x."RollbackRetriedAt" IS NULL AND x."RestoredReleaseId" IS NOT NULL
      AND pr."Trigger" = 'rollback' AND pr."TriggeredByUserId" IS NOT NULL
      AND x."FinishedAt" <= @retry_before AND x."FinishedAt" > @window_start
      AND NOT EXISTS (SELECT 1
                      FROM "DeploymentReleases" n
                      WHERE n."TargetId" = x."TargetId" AND n."OrganizationId" = x."OrganizationId" AND NOT n."IsDeleted"
                        AND n."Id" <> x."Id" AND n."CreatedAt" > x."CreatedAt")
    ORDER BY x."FinishedAt", x."Id"
    LIMIT @batch
    FOR UPDATE OF x SKIP LOCKED
)
UPDATE "DeploymentReleases" r
SET "RollbackRetriedAt" = @now, "UpdatedAt" = @now
FROM due, "DeployTargets" t, "Environments" e
WHERE r."Id" = due."Id" AND t."Id" = r."TargetId" AND t."OrganizationId" = r."OrganizationId" AND e."Id" = t."EnvironmentId"
RETURNING r."Id" AS "ReleaseRowId", r."OrganizationId", r."TargetId", r."ReleaseId", r."RestoredReleaseId", r."HealthInputs",
          t."ProjectId", t."EnvironmentId", e."Name" AS "EnvironmentName", t."Name" AS "TargetName",
          (SELECT pr."TriggeredByUserId"
           FROM "Deployments" d
           JOIN "PipelineRuns" pr ON pr."Id" = d."RunId" AND pr."OrganizationId" = d."OrganizationId"
           WHERE d."Id" = r."DeploymentId" AND d."OrganizationId" = r."OrganizationId") AS "TriggeredByUserId";

-- name: GetRollbackActor :one
SELECT m."Role" AS "Role",
       ARRAY(
           SELECT rb."Role"
           FROM "RoleBindings" rb
           WHERE rb."OrganizationId" = m."OrganizationId" AND rb."Scope" = 'project' AND rb."ProjectId" = @project_id
             AND NOT rb."IsDeleted"
             AND (rb."UserId" = u."Id"
                  OR EXISTS (SELECT 1
                             FROM "TeamMembers" tm
                             JOIN "Teams" t ON t."Id" = tm."TeamId" AND t."OrganizationId" = tm."OrganizationId" AND NOT t."IsDeleted"
                             WHERE tm."TeamId" = rb."TeamId" AND tm."OrganizationId" = rb."OrganizationId"
                               AND tm."UserId" = u."Id" AND NOT tm."IsDeleted"))
           ORDER BY rb."Role"
       )::text[] AS "Bindings"
FROM "Users" u
JOIN "Memberships" m ON m."UserId" = u."Id" AND m."OrganizationId" = @organization_id AND NOT m."IsDeleted"
WHERE u."Id" = @user_id AND NOT u."IsDeleted" AND NOT u."Disabled";
