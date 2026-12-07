package updates

import (
	"context"
	"time"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(config.UpdateCheckTick)
	defer ticker.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "the update check could not run", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
