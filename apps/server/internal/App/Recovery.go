package app

import (
	"context"
	"log/slog"
	"sync"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	environments "github.com/Khaymah/dhow/apps/server/internal/Modules/Environments"
)

func StartRecovery(ctx context.Context, e *environments.Service, log *slog.Logger) func() {
	if e == nil {
		return func() {}
	}
	bgCtx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	background.Go(func() { e.RunRecovery(bgCtx) })
	log.Info("release recovery started", "every", config.RecoveryInterval.String())
	return func() {
		cancel()
		background.Wait()
	}
}
