-- dhow:phase expand
-- dhow:backfill small
-- +goose Up
ALTER TABLE "DeployTargetHosts" ADD COLUMN "ComposeProject" TEXT;

UPDATE "DeployTargetHosts" h
SET "ComposeProject" = r."Project"
FROM (
    SELECT x."HostId", x."Project"
    FROM (
        SELECT th."Id" AS "HostId", t."Settings" -> 'Compose' ->> 'ProjectName' AS "Project",
               row_number() OVER (
                   PARTITION BY th."OrganizationId", th."Host", th."Port", t."Settings" -> 'Compose' ->> 'ProjectName'
                   ORDER BY th."CreatedAt", th."Id"
               ) AS "Rank"
        FROM "DeployTargetHosts" th
        JOIN "DeployTargets" t ON t."Id" = th."TargetId" AND t."OrganizationId" = th."OrganizationId"
        WHERE NOT th."IsDeleted" AND NOT t."IsDeleted" AND t."Kind" = 'compose'
          AND t."Settings" -> 'Compose' ->> 'ProjectName' IS NOT NULL
    ) x
    WHERE x."Rank" = 1
) r
WHERE h."Id" = r."HostId";

-- +goose Down
ALTER TABLE "DeployTargetHosts" DROP COLUMN "ComposeProject";
