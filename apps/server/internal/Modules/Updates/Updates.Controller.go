package updates

import (
	"context"

	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates/Gen"
)

const (
	messageLoaded  = "updates.loaded"
	messageChecked = "updates.checked"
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
