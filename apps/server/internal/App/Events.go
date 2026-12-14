package app

import (
	"context"
	"sync"

	auditanchor "github.com/Khaymah/dhow/apps/server/internal/Core/AuditAnchor"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	streams "github.com/Khaymah/dhow/apps/server/internal/Core/Streams"
	retention "github.com/Khaymah/dhow/apps/server/internal/Database/Retention"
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
	service.WithAnchorKeys(anchorKeys(in.Keys))
	audit.Subscribe(bus, service)
	return service
}

func anchorKeys(km *keys.Manager) auditanchor.Keys {
	if km == nil {
		return nil
	}
	return km.Macs()
}

func retentionFor(in Infra) *retention.Runner {
	return retention.New(retention.Options{
		Pool: in.Pool, Log: in.Log, Now: in.Now, NotifyDays: in.Config.Notify.RetentionDays, AuditDays: in.Config.Audit.RetentionDays,
		Anchors: anchorKeys(in.Keys),
	})
}
