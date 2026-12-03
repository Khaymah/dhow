package app

import (
	"context"

	pipelines "github.com/Khaymah/dhow/apps/server/internal/Modules/Pipelines"
	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
)

const providerGitHub = "github"

type providerDefinitions struct {
	fallback pipelines.Definitions
	sources  *sources.Service
}

var _ pipelines.Definitions = (*providerDefinitions)(nil)

func newProviderDefinitions(in Infra) *providerDefinitions {
	fallback := in.Definitions
	if fallback == nil {
		fallback = pipelines.ProviderDefinitions{}
	}
	return &providerDefinitions{fallback: fallback}
}

func (d *providerDefinitions) Fetch(ctx context.Context, r pipelines.DefinitionRequest) (pipelines.Fetched, error) {
	if r.Provider != providerGitHub || d.sources == nil {
		return d.fallback.Fetch(ctx, r)
	}
	source, found, err := d.sources.FetchDefinition(ctx, r.OrganizationID, r.RepositoryID, r.Sha, r.Path)
	if err != nil {
		return pipelines.Fetched{}, err
	}
	return pipelines.Fetched{Source: source, Sha: r.Sha, Found: found}, nil
}
