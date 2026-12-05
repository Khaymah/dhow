package sources

import (
	"context"
	"errors"
	"fmt"

	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	"github.com/Khaymah/dhow/internal/gitsource"
)

type permissionSet map[string]string

var ErrRepositoryNotInInstallation = errors.New("the repository is not in the GitHub installation anymore")

var (
	permContentsRead = permissionSet{"contents": "read"}
	permReadRefs     = permissionSet{"contents": "read", "pull_requests": "read"}
	permChecksWrite  = permissionSet{"checks": "write"}
)

type repoGrant struct {
	token string
	repo  ghRepository
}

func scopeOK(tok ghToken, repository int64, permissions permissionSet) error {
	for name, level := range permissions {
		if tok.Permissions[name] != level {
			return ErrCheckoutScope
		}
	}
	for name, level := range tok.Permissions {
		if _, asked := permissions[name]; !asked && (name != "metadata" || level != "read") {
			return ErrCheckoutScope
		}
	}
	if len(tok.Repositories) != 1 || tok.Repositories[0].ID != repository {
		return ErrCheckoutScope
	}
	return nil
}

func (s *Service) grantFor(ctx context.Context, a githubAccess, permissions permissionSet) (repoGrant, error) {
	jwt, err := s.appJWT(ctx)
	if err != nil {
		return repoGrant{}, err
	}
	tok, err := s.github.api.installationToken(ctx, jwt, a.Installation, scopeBody(a.ExternalID, permissions))
	if errors.Is(err, ErrGitHubRejected) || errors.Is(err, ErrGitHubNotFound) {
		return repoGrant{}, ErrRepositoryNotInInstallation
	}
	if err != nil {
		return repoGrant{}, err
	}
	if err := scopeOK(tok, a.ExternalID, permissions); err != nil {
		return repoGrant{}, err
	}
	found, err := s.github.api.repository(ctx, tok.Token, a.ExternalID)
	if errors.Is(err, ErrGitHubNotFound) {
		return repoGrant{}, ErrRepositoryNotInInstallation
	}
	if err != nil {
		return repoGrant{}, err
	}
	if found.FullName != a.FullName {
		if err := s.refreshName(ctx, a, found); err != nil {
			return repoGrant{}, err
		}
	}
	return repoGrant{token: tok.Token, repo: found}, nil
}

func (s *Service) refreshName(ctx context.Context, a githubAccess, found ghRepository) error {
	u, err := gitsource.Parse(s.github.api.web + "/" + found.FullName + ".git")
	if err != nil {
		return fmt.Errorf("%w: the repository name is not usable", ErrGitHubResponse)
	}
	_, err = s.queries().GitHubRepositoryRename(ctx, sqlc.GitHubRepositoryRenameParams{
		ID: a.RepoID, OrganizationID: a.Org, FullName: found.FullName, CloneUrl: u.String(),
		DefaultBranch: found.DefaultBranch, Now: s.now(),
	})
	return err
}
