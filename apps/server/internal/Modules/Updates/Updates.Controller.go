package updates

import (
	"context"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates/Gen"
)

const (
	messageLoaded  = "updates.loaded"
	messageChecked = "updates.checked"
	messageApplied = "updates.applyRequested"
)

type Controller struct {
	service *Service
}

var _ gen.StrictServerInterface = (*Controller)(nil)

func NewController(service *Service) *Controller { return &Controller{service: service} }

func (c *Controller) GetUpdates(ctx context.Context, _ gen.GetUpdatesRequestObject) (gen.GetUpdatesResponseObject, error) {
	status, err := c.service.Status(ctx)
	if err != nil {
		return nil, err
	}
	data := statusToGen(status)
	return gen.GetUpdates200JSONResponse{Success: true, Message: ptr(messageLoaded), Data: &data}, nil
}

func (c *Controller) CheckForUpdates(ctx context.Context, _ gen.CheckForUpdatesRequestObject) (gen.CheckForUpdatesResponseObject, error) {
	status, err := c.service.Check(ctx)
	if err != nil {
		return nil, err
	}
	data := statusToGen(status)
	return gen.CheckForUpdates200JSONResponse{Success: true, Message: ptr(messageChecked), Data: &data}, nil
}

func factorOf(f gen.CurrentFactor) auth.Factor {
	out := auth.Factor{Method: string(f.Method)}
	if f.Password != nil {
		out.Password = *f.Password
	}
	if f.Code != nil {
		out.Code = *f.Code
	}
	if f.ChallengeId != nil {
		out.ChallengeID = *f.ChallengeId
	}
	if f.Credential != nil {
		out.Credential = *f.Credential
	}
	return out
}

func (c *Controller) ApplyUpdate(ctx context.Context, req gen.ApplyUpdateRequestObject) (gen.ApplyUpdateResponseObject, error) {
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	status, err := c.service.Apply(ctx, req.Body.Version, factorOf(req.Body.CurrentFactor))
	if err != nil {
		return nil, err
	}
	data := statusToGen(status)
	return gen.ApplyUpdate200JSONResponse{Success: true, Message: ptr(messageApplied), Data: &data}, nil
}
