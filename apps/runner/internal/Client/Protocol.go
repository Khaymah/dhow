package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
)

type negotiator struct {
	min, max  int
	selected  atomic.Int64
	steppedAt atomic.Int64
	now       func() time.Time
	log       *slog.Logger
}

func newNegotiator(lowest, highest int, now func() time.Time, log *slog.Logger) *negotiator {
	if lowest <= 0 {
		lowest = config.ProtocolMin
	}
	if highest <= 0 {
		highest = config.ProtocolMax
	}
	n := &negotiator{min: lowest, max: highest, now: now, log: log}
	n.selected.Store(int64(highest))
	return n
}

func (n *negotiator) apply(h http.Header) int {
	current := int(n.selected.Load())
	if current < n.max && n.now().UnixNano()-n.steppedAt.Load() >= int64(config.ProtocolRetryAfter) {
		n.selected.CompareAndSwap(int64(current), int64(n.max))
		current = int(n.selected.Load())
	}
	h.Set(config.ProtocolHeader, strconv.Itoa(current))
	h.Set(config.ProtocolMaxHeader, strconv.Itoa(n.max))
	return current
}

type ProtocolError struct {
	ServerMin, ServerCurrent int
	RunnerMin, RunnerMax     int
}

func (e *ProtocolError) Error() string {
	if e.ServerCurrent > 0 && e.ServerCurrent < e.RunnerMin {
		return fmt.Sprintf("the server speaks protocol %d at most and this runner needs %d or newer; update the server", e.ServerCurrent, e.RunnerMin)
	}
	if e.ServerMin > 0 {
		return fmt.Sprintf("the server needs runner protocol %d or newer and this runner speaks up to %d; update dhow-runner with get.sh --component runner", e.ServerMin, e.RunnerMax)
	}
	return fmt.Sprintf("the server refused runner protocol %d; update dhow-runner with get.sh --component runner", e.RunnerMax)
}

func (e *ProtocolError) Unwrap() error { return ErrUpgradeRequired }

func headerInt(h http.Header, name string) int {
	n, err := strconv.Atoi(h.Get(name))
	if err != nil || n < 1 {
		return 0
	}
	return n
}

func (n *negotiator) handle(ctx context.Context, err error, sent int) (bool, error) {
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeFailedPrecondition || ce.Message() != CodeUpgradeRequired {
		return false, err
	}
	meta := ce.Meta()
	if selected := headerInt(meta, config.ProtocolSelectedHeader); selected >= n.min && selected <= n.max && selected < sent {
		n.selected.Store(int64(selected))
		n.steppedAt.Store(n.now().UnixNano())
		n.log.WarnContext(ctx, "the server speaks an older runner protocol; stepping down",
			"sent", sent, "selected", selected, "highest", n.max)
		return true, err
	}
	return false, errors.Join(&ProtocolError{
		ServerMin: headerInt(meta, config.ProtocolMinHeader), ServerCurrent: headerInt(meta, config.ProtocolCurrentHeader),
		RunnerMin: n.min, RunnerMax: n.max,
	}, err)
}
