package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	middleware "github.com/Khaymah/dhow/apps/server/internal/Core/Middleware"
)

const (
	targetDeprecatedOperation = "api_operation"
	auditSunsetFormat         = time.DateOnly
)

func DeprecatedOperations() []middleware.DeprecatedOperation { return nil }

func NewDeprecations(bus *eventbus.Bus, log *slog.Logger, now func() time.Time) *middleware.Deprecations {
	return middleware.NewDeprecations(DeprecatedOperations(), deprecatedUseRecorder(bus, log), now)
}

func deprecatedUseRecorder(bus *eventbus.Bus, log *slog.Logger) middleware.DeprecationRecorder {
	return func(ctx context.Context, op middleware.DeprecatedOperation) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok || !p.ViaToken() {
			return
		}
		actor := p.UserID
		orgs := make([]uuid.UUID, 0, len(p.Memberships))
		for _, m := range p.Memberships {
			orgs = append(orgs, m.OrganizationID)
		}
		err := bus.Publish(ctx, eventbus.Event{Name: eventbus.APIDeprecatedUsed, Payload: eventbus.Audited{
			OrganizationIDs: orgs, ActorUserID: &actor, TargetType: targetDeprecatedOperation, TargetID: op.Key(),
			IP: auth.RequestMetaFrom(ctx).IPString(), Data: map[string]string{"Operation": op.Key(), "Sunset": op.Sunset.UTC().Format(auditSunsetFormat)},
		}})
		if err != nil {
			log.WarnContext(ctx, "record the use of a deprecated operation", "operation", op.Key(), "error", err)
		}
	}
}
