package app

import (
	"context"
	"sync"

	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
)

func StartUpdates(ctx context.Context, u *updates.Service) func() {
	if u == nil {
		return func() {}
	}
	bgCtx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	background.Go(func() { u.Run(bgCtx) })
	return func() {
		cancel()
		background.Wait()
	}
}
