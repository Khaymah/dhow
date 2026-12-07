package sources

import (
	"context"

	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Gen"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
)

const (
	messageGitLabApps        = "sources.gitlab.applications.loaded"
	messageGitLabAppSaved    = "sources.gitlab.application.saved"
	messageGitLabAppRemoved  = "sources.gitlab.application.removed"
	messageGitLabFlowStarted = "sources.gitlab.flow.started"
	messageGitLabLinked      = "sources.gitlab.linked"
	messageGitLabManual      = "sources.gitlab.manual"
)

func setupModeOf(v string) *gen.RepositorySetupMode {
	if v == "" {
		return nil
	}
	m := gen.RepositorySetupMode(v)
	return &m
}

func applicationToGen(a models.GitLabApplication) gen.GitLabApplication {
	return gen.GitLabApplication{
		Id: a.ID, BaseUrl: a.BaseURL, ClientId: a.ClientID, RedirectUri: a.RedirectURI, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func (c *Controller) ListGitLabApplications(
	ctx context.Context, _ gen.ListGitLabApplicationsRequestObject,
) (gen.ListGitLabApplicationsResponseObject, error) {
	apps, err := c.service.ListGitLabApplications(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]gen.GitLabApplication, 0, len(apps))
	for _, a := range apps {
		out = append(out, applicationToGen(a))
	}
	return gen.ListGitLabApplications200JSONResponse{Success: true, Message: ptrOf(messageGitLabApps), Data: &out}, nil
}

func (c *Controller) SaveGitLabApplication(
	ctx context.Context, req gen.SaveGitLabApplicationRequestObject,
) (gen.SaveGitLabApplicationResponseObject, error) {
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	secret := ""
	if req.Body.ClientSecret != nil {
		secret = *req.Body.ClientSecret
	}
	app, err := c.service.SaveGitLabApplication(ctx, models.GitLabApplicationInput{
		BaseURL: req.Body.BaseUrl, ClientID: req.Body.ClientId, ClientSecret: secret,
	})
	if err != nil {
		return nil, err
	}
	data := applicationToGen(app)
	return gen.SaveGitLabApplication200JSONResponse{Success: true, Message: ptrOf(messageGitLabAppSaved), Data: &data}, nil
}

func (c *Controller) RemoveGitLabApplication(
	ctx context.Context, req gen.RemoveGitLabApplicationRequestObject,
) (gen.RemoveGitLabApplicationResponseObject, error) {
	if err := c.service.RemoveGitLabApplication(ctx, req.ApplicationId); err != nil {
		return nil, err
	}
	return gen.RemoveGitLabApplication200JSONResponse{Success: true, Message: ptrOf(messageGitLabAppRemoved)}, nil
}

func (c *Controller) ListGitLabChoices(ctx context.Context, _ gen.ListGitLabChoicesRequestObject) (gen.ListGitLabChoicesResponseObject, error) {
	choices, err := c.service.GitLabChoices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]gen.GitLabChoice, 0, len(choices))
	for _, ch := range choices {
		out = append(out, gen.GitLabChoice{BaseUrl: ch.BaseURL, RedirectUri: ch.RedirectURI})
	}
	return gen.ListGitLabChoices200JSONResponse{Success: true, Message: ptrOf(messageGitLabApps), Data: &out}, nil
}

func (c *Controller) StartGitLabFlow(ctx context.Context, req gen.StartGitLabFlowRequestObject) (gen.StartGitLabFlowResponseObject, error) {
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	flow, err := c.service.StartGitLab(ctx, req.Id, req.ProjectId, models.GitLabFlowInput{BaseURL: req.Body.BaseUrl, Project: req.Body.Project})
	if err != nil {
		return nil, err
	}
	data := gen.GitLabFlow{AuthorizeUrl: flow.AuthorizeURL, ExpiresAt: flow.ExpiresAt}
	return gen.StartGitLabFlow200JSONResponse{Success: true, Message: ptrOf(messageGitLabFlowStarted), Data: &data}, nil
}

func (c *Controller) CompleteGitLabFlow(
	ctx context.Context, req gen.CompleteGitLabFlowRequestObject,
) (gen.CompleteGitLabFlowResponseObject, error) {
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	repo, err := c.service.CompleteGitLab(ctx, req.Id, req.ProjectId, models.GitLabCallback{State: req.Body.State, Code: req.Body.Code})
	if err != nil {
		return nil, err
	}
	data := c.toGen(repo)
	return gen.CompleteGitLabFlow201JSONResponse{Success: true, Message: ptrOf(messageGitLabLinked), Data: &data}, nil
}

func (c *Controller) LinkGitLabManually(
	ctx context.Context, req gen.LinkGitLabManuallyRequestObject,
) (gen.LinkGitLabManuallyResponseObject, error) {
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	l, err := c.service.LinkGitLabManual(ctx, req.Id, req.ProjectId, models.GitLabManualInput{
		BaseURL: req.Body.BaseUrl, Project: req.Body.Project, CloneURL: derefString(req.Body.CloneUrl), DefaultBranch: req.Body.DefaultBranch,
	})
	if err != nil {
		return nil, err
	}
	return gen.LinkGitLabManually201JSONResponse{Success: true, Message: ptrOf(messageGitLabManual), Data: c.withSecret(l)}, nil
}

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
