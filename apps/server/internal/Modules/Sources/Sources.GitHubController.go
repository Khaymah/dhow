package sources

import (
	"context"

	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Gen"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
)

const (
	messageAppLoaded         = "sources.githubApp.loaded"
	messageManifestStarted   = "sources.githubApp.manifestStarted"
	messageAppCreated        = "sources.githubApp.created"
	messageAppRemoved        = "sources.githubApp.removed"
	messageConnectionsLoaded = "sources.gitConnections.loaded"
	messageInstallStarted    = "sources.githubInstall.started"
	messageConnectionAdded   = "sources.gitConnection.created"
	messageConnectionExists  = "sources.gitConnection.exists"
	messageConnectionClosed  = "sources.gitConnection.revoked"
	messageRepositoriesList  = "sources.gitConnection.repositories"
)

func githubAppToGen(a models.GitHubApp) gen.GitHubApp {
	out := gen.GitHubApp{Configured: a.Configured, WebhookUrl: a.WebhookURL}
	if !a.Configured {
		return out
	}
	out.AppId, out.Slug, out.InstallUrl, out.CreatedAt = &a.AppID, &a.Slug, &a.InstallURL, &a.CreatedAt
	return out
}

func connectionToGen(c models.GitConnection) gen.GitConnection {
	out := gen.GitConnection{
		Id: c.ID, Provider: gen.GitProvider(c.Provider), State: gen.GitConnectionState(c.State), CreatedAt: c.CreatedAt,
		AccountLogin: optional(c.AccountLogin),
	}
	if c.InstallationID > 0 {
		out.InstallationId = &c.InstallationID
	}
	return out
}

func (c *Controller) GetGitHubApp(ctx context.Context, _ gen.GetGitHubAppRequestObject) (gen.GetGitHubAppResponseObject, error) {
	a, err := c.service.GitHubApp(ctx)
	if err != nil {
		return nil, err
	}
	data := githubAppToGen(a)
	return gen.GetGitHubApp200JSONResponse{Success: true, Message: ptrOf(messageAppLoaded), Data: &data}, nil
}

func (c *Controller) StartGitHubManifest(
	ctx context.Context, req gen.StartGitHubManifestRequestObject,
) (gen.StartGitHubManifestResponseObject, error) {
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	in := models.ManifestInput{}
	if req.Body.Name != nil {
		in.Name = *req.Body.Name
	}
	if req.Body.Organization != nil {
		in.Organization = *req.Body.Organization
	}
	m, err := c.service.StartGitHubManifest(ctx, in)
	if err != nil {
		return nil, err
	}
	data := gen.GitHubManifest{PostUrl: m.PostURL, Manifest: m.Manifest, ExpiresAt: m.ExpiresAt}
	return gen.StartGitHubManifest200JSONResponse{Success: true, Message: ptrOf(messageManifestStarted), Data: &data}, nil
}

func (c *Controller) FinishGitHubManifest(
	ctx context.Context, req gen.FinishGitHubManifestRequestObject,
) (gen.FinishGitHubManifestResponseObject, error) {
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	a, err := c.service.FinishGitHubManifest(ctx, req.Body.Code, req.Body.State)
	if err != nil {
		return nil, err
	}
	data := githubAppToGen(a)
	return gen.FinishGitHubManifest200JSONResponse{Success: true, Message: ptrOf(messageAppCreated), Data: &data}, nil
}

func (c *Controller) RemoveGitHubApp(ctx context.Context, _ gen.RemoveGitHubAppRequestObject) (gen.RemoveGitHubAppResponseObject, error) {
	a, err := c.service.RemoveGitHubApp(ctx)
	if err != nil {
		return nil, err
	}
	data := githubAppToGen(a)
	return gen.RemoveGitHubApp200JSONResponse{Success: true, Message: ptrOf(messageAppRemoved), Data: &data}, nil
}

func (c *Controller) ListGitConnections(
	ctx context.Context, req gen.ListGitConnectionsRequestObject,
) (gen.ListGitConnectionsResponseObject, error) {
	rows, err := c.service.ListGitConnections(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	data := make([]gen.GitConnection, 0, len(rows))
	for _, r := range rows {
		data = append(data, connectionToGen(r))
	}
	return gen.ListGitConnections200JSONResponse{Success: true, Message: ptrOf(messageConnectionsLoaded), Data: &data}, nil
}

func (c *Controller) StartGitHubInstall(
	ctx context.Context, req gen.StartGitHubInstallRequestObject,
) (gen.StartGitHubInstallResponseObject, error) {
	in, err := c.service.StartGitHubInstall(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	data := gen.GitHubInstall{InstallUrl: in.InstallURL, ExpiresAt: in.ExpiresAt}
	return gen.StartGitHubInstall200JSONResponse{Success: true, Message: ptrOf(messageInstallStarted), Data: &data}, nil
}

func (c *Controller) FinishGitHubInstall(
	ctx context.Context, req gen.FinishGitHubInstallRequestObject,
) (gen.FinishGitHubInstallResponseObject, error) {
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	got, err := c.service.FinishGitHubInstall(ctx, req.Id, models.InstallResult{
		InstallationID: req.Body.InstallationId, Code: req.Body.Code, State: req.Body.State,
	})
	if err != nil {
		return nil, err
	}
	data := connectionToGen(got.Connection)
	if got.Created {
		return gen.FinishGitHubInstall201JSONResponse{Success: true, Message: ptrOf(messageConnectionAdded), Data: &data}, nil
	}
	return gen.FinishGitHubInstall200JSONResponse{Success: true, Message: ptrOf(messageConnectionExists), Data: &data}, nil
}

func (c *Controller) RevokeGitConnection(
	ctx context.Context, req gen.RevokeGitConnectionRequestObject,
) (gen.RevokeGitConnectionResponseObject, error) {
	got, err := c.service.RevokeGitConnection(ctx, req.Id, req.ConnectionId)
	if err != nil {
		return nil, err
	}
	data := connectionToGen(got)
	return gen.RevokeGitConnection200JSONResponse{Success: true, Message: ptrOf(messageConnectionClosed), Data: &data}, nil
}

func (c *Controller) ListGitConnectionRepositories(
	ctx context.Context, req gen.ListGitConnectionRepositoriesRequestObject,
) (gen.ListGitConnectionRepositoriesResponseObject, error) {
	rows, err := c.service.ListConnectionRepositories(ctx, req.Id, req.ConnectionId)
	if err != nil {
		return nil, err
	}
	items := make([]gen.GitConnectionRepository, 0, len(rows.Items))
	for _, r := range rows.Items {
		items = append(items, gen.GitConnectionRepository{ExternalId: r.ExternalID, FullName: r.FullName, DefaultBranch: r.DefaultBranch, Private: r.Private})
	}
	data := gen.GitConnectionRepositories{Repositories: items, Truncated: rows.Truncated}
	return gen.ListGitConnectionRepositories200JSONResponse{Success: true, Message: ptrOf(messageRepositoriesList), Data: &data}, nil
}
