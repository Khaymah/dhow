-- name: GetAuditRetentionFacts :one
SELECT
    EXISTS (SELECT 1 FROM "AuditEvents" e WHERE e."CreatedAt" < now() - make_interval(days => @retention_days::int)) AS "HasExpired",
    EXISTS (SELECT 1 FROM "AuditAnchors") AS "HasAnchor";
