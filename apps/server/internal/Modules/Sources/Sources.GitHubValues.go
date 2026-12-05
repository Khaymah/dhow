package sources

import (
	"context"

	"github.com/google/uuid"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

const (
	tableGitHubApps       = "GitHubApps"
	githubKeyMaxPlaintext = 8192
	githubKeyMaxSealed    = 16384
	githubSecretMaxPlain  = 256
	githubSecretMaxSealed = 1024
	githubKeyColumn       = "PrivateKeySealed"
	githubWebhookColumn   = "WebhookSecretSealed"
	githubClientColumn    = "ClientSecretSealed"
)

func GitHubPrivateKeySpec() keys.Spec {
	return keys.Spec{
		Table: tableGitHubApps, Column: githubKeyColumn, Label: config.GitHubAppKeySealLabel, Owner: keys.OwnerInstance,
		MaxPlaintext: githubKeyMaxPlaintext, MaxSealed: githubKeyMaxSealed,
	}
}

func GitHubWebhookSecretSpec() keys.Spec {
	return keys.Spec{
		Table: tableGitHubApps, Column: githubWebhookColumn, Label: config.GitHubAppWebhookSealLabel, Owner: keys.OwnerInstance,
		MaxPlaintext: githubSecretMaxPlain, MaxSealed: githubSecretMaxSealed,
	}
}

func GitHubClientSecretSpec() keys.Spec {
	return keys.Spec{
		Table: tableGitHubApps, Column: githubClientColumn, Label: config.GitHubAppClientSealLabel, Owner: keys.OwnerInstance,
		MaxPlaintext: githubSecretMaxPlain, MaxSealed: githubSecretMaxSealed,
	}
}

func gitHubValueLocations() []keys.Location {
	return []keys.Location{
		keys.RowLocation[sqlc.ScanGitHubAppPrivateKeysRow]{
			Of: GitHubPrivateKeySpec(),
			ScanRows: func(ctx context.Context, q *sqlc.Queries, after uuid.UUID, limit int32) ([]sqlc.ScanGitHubAppPrivateKeysRow, error) {
				return q.ScanGitHubAppPrivateKeys(ctx, sqlc.ScanGitHubAppPrivateKeysParams{After: after, Batch: limit})
			},
			Read: func(r sqlc.ScanGitHubAppPrivateKeysRow) (uuid.UUID, keys.Owner, []byte, []byte) {
				return r.Id, keys.InstanceOwner(), githubContext(contextAppKey, r.Id), r.Sealed
			},
			ReplaceRow: func(ctx context.Context, q *sqlc.Queries, id uuid.UUID, old, sealed []byte) (int64, error) {
				return q.ReplaceGitHubAppPrivateKeys(ctx, sqlc.ReplaceGitHubAppPrivateKeysParams{Sealed: sealed, ID: id, Old: old})
			},
			CountByKeys: func(ctx context.Context, q *sqlc.Queries, ids [][]byte) (int64, error) {
				return q.CountGitHubAppPrivateKeysUnder(ctx, ids)
			},
		},
		keys.RowLocation[sqlc.ScanGitHubAppWebhookSecretsRow]{
			Of: GitHubWebhookSecretSpec(),
			ScanRows: func(ctx context.Context, q *sqlc.Queries, after uuid.UUID, limit int32) ([]sqlc.ScanGitHubAppWebhookSecretsRow, error) {
				return q.ScanGitHubAppWebhookSecrets(ctx, sqlc.ScanGitHubAppWebhookSecretsParams{After: after, Batch: limit})
			},
			Read: func(r sqlc.ScanGitHubAppWebhookSecretsRow) (uuid.UUID, keys.Owner, []byte, []byte) {
				return r.Id, keys.InstanceOwner(), githubContext(contextAppWebhook, r.Id), r.Sealed
			},
			ReplaceRow: func(ctx context.Context, q *sqlc.Queries, id uuid.UUID, old, sealed []byte) (int64, error) {
				return q.ReplaceGitHubAppWebhookSecrets(ctx, sqlc.ReplaceGitHubAppWebhookSecretsParams{Sealed: sealed, ID: id, Old: old})
			},
			CountByKeys: func(ctx context.Context, q *sqlc.Queries, ids [][]byte) (int64, error) {
				return q.CountGitHubAppWebhookSecretsUnder(ctx, ids)
			},
		},
		keys.RowLocation[sqlc.ScanGitHubAppClientSecretsRow]{
			Of: GitHubClientSecretSpec(),
			ScanRows: func(ctx context.Context, q *sqlc.Queries, after uuid.UUID, limit int32) ([]sqlc.ScanGitHubAppClientSecretsRow, error) {
				return q.ScanGitHubAppClientSecrets(ctx, sqlc.ScanGitHubAppClientSecretsParams{After: after, Batch: limit})
			},
			Read: func(r sqlc.ScanGitHubAppClientSecretsRow) (uuid.UUID, keys.Owner, []byte, []byte) {
				return r.Id, keys.InstanceOwner(), githubContext(contextAppClient, r.Id), r.Sealed
			},
			ReplaceRow: func(ctx context.Context, q *sqlc.Queries, id uuid.UUID, old, sealed []byte) (int64, error) {
				return q.ReplaceGitHubAppClientSecrets(ctx, sqlc.ReplaceGitHubAppClientSecretsParams{Sealed: sealed, ID: id, Old: old})
			},
			CountByKeys: func(ctx context.Context, q *sqlc.Queries, ids [][]byte) (int64, error) {
				return q.CountGitHubAppClientSecretsUnder(ctx, ids)
			},
		},
	}
}
