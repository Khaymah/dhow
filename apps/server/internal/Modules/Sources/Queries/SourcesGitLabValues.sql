-- name: ScanGitLabApplicationSecrets :many
SELECT "Id", "ClientSecretSealed" AS "Sealed"
FROM "GitLabApplications"
WHERE "ClientSecretSealed" IS NOT NULL AND "Id" > @after::uuid
ORDER BY "Id"
LIMIT @batch
FOR UPDATE SKIP LOCKED;

-- name: ReplaceGitLabApplicationSecrets :execrows
UPDATE "GitLabApplications" SET "ClientSecretSealed" = @sealed WHERE "Id" = @id AND "ClientSecretSealed" = @old;

-- name: CountGitLabApplicationSecretsUnder :one
SELECT count(*)::bigint FROM "GitLabApplications"
WHERE "ClientSecretSealed" IS NOT NULL AND get_byte("ClientSecretSealed", 0) = 3 AND substring("ClientSecretSealed" FROM 2 FOR 16) = ANY(@data_keys::bytea[]);

-- name: ScanRepositoryApiTokens :many
SELECT "Id", "ProjectId", "ApiTokenSealed" AS "Sealed"
FROM "Repositories"
WHERE "ApiTokenSealed" IS NOT NULL AND "Id" > @after::uuid
ORDER BY "Id"
LIMIT @batch
FOR UPDATE SKIP LOCKED;

-- name: ReplaceRepositoryApiTokens :execrows
UPDATE "Repositories" SET "ApiTokenSealed" = @sealed WHERE "Id" = @id AND "ApiTokenSealed" = @old;

-- name: CountRepositoryApiTokensUnder :one
SELECT count(*)::bigint FROM "Repositories"
WHERE "ApiTokenSealed" IS NOT NULL AND get_byte("ApiTokenSealed", 0) = 3 AND substring("ApiTokenSealed" FROM 2 FOR 16) = ANY(@data_keys::bytea[]);
