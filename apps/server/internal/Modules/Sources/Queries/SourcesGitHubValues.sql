-- name: ScanGitHubAppPrivateKeys :many
SELECT "Id", "PrivateKeySealed" AS "Sealed"
FROM "GitHubApps"
WHERE "PrivateKeySealed" IS NOT NULL AND "Id" > @after::uuid
ORDER BY "Id"
LIMIT @batch
FOR UPDATE SKIP LOCKED;

-- name: ReplaceGitHubAppPrivateKeys :execrows
UPDATE "GitHubApps" SET "PrivateKeySealed" = @sealed WHERE "Id" = @id AND "PrivateKeySealed" = @old;

-- name: CountGitHubAppPrivateKeysUnder :one
SELECT count(*)::bigint FROM "GitHubApps"
WHERE "PrivateKeySealed" IS NOT NULL AND get_byte("PrivateKeySealed", 0) = 3 AND substring("PrivateKeySealed" FROM 2 FOR 16) = ANY(@data_keys::bytea[]);

-- name: ScanGitHubAppWebhookSecrets :many
SELECT "Id", "WebhookSecretSealed" AS "Sealed"
FROM "GitHubApps"
WHERE "WebhookSecretSealed" IS NOT NULL AND "Id" > @after::uuid
ORDER BY "Id"
LIMIT @batch
FOR UPDATE SKIP LOCKED;

-- name: ReplaceGitHubAppWebhookSecrets :execrows
UPDATE "GitHubApps" SET "WebhookSecretSealed" = @sealed WHERE "Id" = @id AND "WebhookSecretSealed" = @old;

-- name: CountGitHubAppWebhookSecretsUnder :one
SELECT count(*)::bigint FROM "GitHubApps"
WHERE "WebhookSecretSealed" IS NOT NULL AND get_byte("WebhookSecretSealed", 0) = 3 AND substring("WebhookSecretSealed" FROM 2 FOR 16) = ANY(@data_keys::bytea[]);

-- name: ScanGitHubAppClientSecrets :many
SELECT "Id", "ClientSecretSealed" AS "Sealed"
FROM "GitHubApps"
WHERE "ClientSecretSealed" IS NOT NULL AND "Id" > @after::uuid
ORDER BY "Id"
LIMIT @batch
FOR UPDATE SKIP LOCKED;

-- name: ReplaceGitHubAppClientSecrets :execrows
UPDATE "GitHubApps" SET "ClientSecretSealed" = @sealed WHERE "Id" = @id AND "ClientSecretSealed" = @old;

-- name: CountGitHubAppClientSecretsUnder :one
SELECT count(*)::bigint FROM "GitHubApps"
WHERE "ClientSecretSealed" IS NOT NULL AND get_byte("ClientSecretSealed", 0) = 3 AND substring("ClientSecretSealed" FROM 2 FOR 16) = ANY(@data_keys::bytea[]);
