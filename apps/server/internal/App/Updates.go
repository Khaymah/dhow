package app

import (
	"context"
	"sync"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

func NewUpdateSources(network config.Updates, dev bool) (metadata, targets updatefeed.Source, err error) {
	sources, err := updates.NewSources(updates.FeedOptions{Network: network, Dev: dev})
	if err != nil {
		return nil, nil, err
	}
	return sources.Metadata, sources.Targets, nil
}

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
