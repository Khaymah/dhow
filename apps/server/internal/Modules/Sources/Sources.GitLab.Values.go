package sources

import (
	"context"

	"github.com/google/uuid"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
	"github.com/Khaymah/dhow/internal/netguard"
)

const (
	contextGitLabApp   = "gitlab-secret:"
	contextGitLabAPI   = "gitlab-token:"
	clientSecretMax    = 1024
	clientSecretSealed = 2048
	apiTokenMax        = 512
	apiTokenSealedMax  = 4096
)

func GitLabClientSecretSpec() keys.Spec {
	return keys.Spec{
		Table: "GitLabApplications", Column: "ClientSecretSealed", Label: config.GitLabClientSecretLabel, Owner: keys.OwnerInstance,
		MaxPlaintext: clientSecretMax, MaxSealed: clientSecretSealed,
	}
}

func GitLabAPITokenSpec() keys.Spec {
	return keys.Spec{
		Table: tableRepositories, Column: "ApiTokenSealed", Label: config.GitLabAPITokenLabel, Owner: keys.OwnerProject,
		MaxPlaintext: apiTokenMax, MaxSealed: apiTokenSealedMax,
	}
}

func gitLabValueLocations() []keys.Location {
	return []keys.Location{
		keys.RowLocation[sqlc.ScanGitLabApplicationSecretsRow]{
			Of: GitLabClientSecretSpec(),
			ScanRows: func(ctx context.Context, q *sqlc.Queries, after uuid.UUID, limit int32) ([]sqlc.ScanGitLabApplicationSecretsRow, error) {
				return q.ScanGitLabApplicationSecrets(ctx, sqlc.ScanGitLabApplicationSecretsParams{After: after, Batch: limit})
			},
			Read: func(r sqlc.ScanGitLabApplicationSecretsRow) (uuid.UUID, keys.Owner, []byte, []byte) {
				return r.Id, keys.InstanceOwner(), sealContext(contextGitLabApp, r.Id), r.Sealed
			},
			ReplaceRow: func(ctx context.Context, q *sqlc.Queries, id uuid.UUID, old, sealed []byte) (int64, error) {
				return q.ReplaceGitLabApplicationSecrets(ctx, sqlc.ReplaceGitLabApplicationSecretsParams{Sealed: sealed, ID: id, Old: old})
			},
			CountByKeys: func(ctx context.Context, q *sqlc.Queries, ids [][]byte) (int64, error) {
				return q.CountGitLabApplicationSecretsUnder(ctx, ids)
			},
		},
		keys.RowLocation[sqlc.ScanRepositoryApiTokensRow]{
			Of: GitLabAPITokenSpec(),
			ScanRows: func(ctx context.Context, q *sqlc.Queries, after uuid.UUID, limit int32) ([]sqlc.ScanRepositoryApiTokensRow, error) {
				return q.ScanRepositoryApiTokens(ctx, sqlc.ScanRepositoryApiTokensParams{After: after, Batch: limit})
			},
			Read: func(r sqlc.ScanRepositoryApiTokensRow) (uuid.UUID, keys.Owner, []byte, []byte) {
				return r.Id, keys.ProjectOwner(r.ProjectId), sealContext(contextGitLabAPI, r.Id), r.Sealed
			},
			ReplaceRow: func(ctx context.Context, q *sqlc.Queries, id uuid.UUID, old, sealed []byte) (int64, error) {
				return q.ReplaceRepositoryApiTokens(ctx, sqlc.ReplaceRepositoryApiTokensParams{Sealed: sealed, ID: id, Old: old})
			},
			CountByKeys: func(ctx context.Context, q *sqlc.Queries, ids [][]byte) (int64, error) {
				return q.CountRepositoryApiTokensUnder(ctx, ids)
			},
		},
	}
}

type gitlabState struct {
	gitlab        gitlabAPI
	gitlabSecrets *keys.Column
	apiTokens     *keys.Column
}

func (s *Service) initGitLab(o Options) error {
	var err error
	if s.gitlabSecrets, err = o.Values.Column(GitLabClientSecretSpec()); err != nil {
		return err
	}
	if s.apiTokens, err = o.Values.Column(GitLabAPITokenSpec()); err != nil {
		return err
	}
	s.gitlab = gitlabAPI{http: o.Dialer.HTTPClient(netguard.ClientOptions{TLS: o.APITLS})}
	s.providers[models.ProviderGitLab] = gitlabProvider{svc: s}
	return nil
}
