package app

import (
	"context"
	"sync"

	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	streams "github.com/Khaymah/dhow/apps/server/internal/Core/Streams"
	audit "github.com/Khaymah/dhow/apps/server/internal/Modules/Audit"
	events "github.com/Khaymah/dhow/apps/server/internal/Modules/Events"
)

func eventsFor(in Infra, bus *eventbus.Bus, revocations *streams.Revocations, snapshot events.OverviewSource) *events.Service {
	service := events.NewService(events.Options{
		DB: in.Pool, Listen: events.Listener(listener(in.Pool)), Limits: in.Config.Logs, WriteWait: in.LogStreamWriteWait, Log: in.Log, Now: in.Now,
		Revocations: revocations, Overview: snapshot,
	})
	events.Subscribe(bus, service)
	return service
}

func StartEvents(ctx context.Context, s *events.Service) func() {
	bgCtx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	background.Go(func() { s.Run(bgCtx) })
	return func() {
		cancel()
		background.Wait()
	}
}

func auditFor(in Infra, bus *eventbus.Bus) *audit.Service {
	service := audit.NewService(in.Pool, in.Log, in.Now)
	audit.Subscribe(bus, service)
	return service
}
