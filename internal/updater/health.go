package updater

import (
	"context"
	"time"
)

func (e *Engine) waitHealthy(ctx context.Context, wantSha string) error {
	restarts, err := e.probe.Restarts(ctx)
	if err != nil {
		return fail(CodeHealthFailed, "read the restart count: %w", err)
	}
	deadline := e.cfg.Now().Add(e.cfg.HealthDeadline)
	var stableSince time.Time
	for {
		healthy := e.healthy(ctx, wantSha, restarts)
		now := e.cfg.Now()
		switch {
		case healthy && stableSince.IsZero():
			stableSince = now
		case !healthy && !stableSince.IsZero():
			return fail(CodeHealthFailed, "dhow stopped being ready %s after it first was", now.Sub(stableSince).Round(time.Second))
		case !healthy && now.After(deadline):
			return fail(CodeHealthFailed, "dhow was not ready on the expected binary within %s", e.cfg.HealthDeadline)
		}
		if healthy && now.Sub(stableSince) >= e.cfg.StableWindow {
			return nil
		}
		if err := e.cfg.Sleep(ctx, e.cfg.PollInterval); err != nil {
			return fail(CodeHealthFailed, "the health check was cut short: %w", err)
		}
	}
}

func (e *Engine) healthy(ctx context.Context, wantSha string, restarts int) bool {
	if e.probe.Ready(ctx) != nil {
		return false
	}
	sha, err := e.probe.RunningSha256(ctx)
	if err != nil || sha != wantSha {
		return false
	}
	now, err := e.probe.Restarts(ctx)
	return err == nil && now == restarts
}
