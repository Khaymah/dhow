package system

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	streams "github.com/Khaymah/dhow/apps/server/internal/Core/Streams"
	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/System/Gen"
)

const (
	streamReportPath      = "/system/live-stream-report"
	messageStreamReported = "system.stream.reported"
	messageInvalidValue   = "errors.validationFailed"
	fieldVerdict          = "Verdict"

	streamReportBurst   = 4
	streamReportRefill  = 15 * time.Second
	streamReportTracked = 1024
)

type StreamReader interface {
	StreamFacts() (installer.StreamFacts, bool)
}

type StreamWatch struct {
	mu    sync.Mutex
	facts installer.StreamFacts
	known bool
	rate  *streams.OpenRate
	now   func() time.Time
}

func NewStreamWatch(now func() time.Time) *StreamWatch {
	if now == nil {
		now = time.Now
	}
	return &StreamWatch{rate: streams.NewOpenRate(streamReportBurst, streamReportRefill, streamReportTracked), now: now}
}

func (w *StreamWatch) Record(user uuid.UUID, delayed bool) error {
	if w == nil {
		return apperrors.ServiceUnavailable()
	}
	at := w.now()
	if err := w.rate.Allow(user, at); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.facts, w.known = installer.StreamFacts{Delayed: delayed, At: at}, true
	return nil
}

func (w *StreamWatch) StreamFacts() (installer.StreamFacts, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.facts, w.known
}

func (c *Controller) WithStreamWatch(w *StreamWatch) *Controller {
	c.stream = w
	return c
}

func (c *Controller) ReportLiveStream(ctx context.Context, req gen.ReportLiveStreamRequestObject) (gen.ReportLiveStreamResponseObject, error) {
	principal, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, apperrors.Unauthenticated()
	}
	if req.Body == nil {
		return nil, apperrors.BadRequest()
	}
	if !req.Body.Verdict.Valid() {
		return nil, apperrors.ValidationFailed(apperrors.IErrorDetail{Field: fieldVerdict, Message: messageInvalidValue})
	}
	if err := c.stream.Record(principal.UserID, req.Body.Verdict == gen.Delayed); err != nil {
		return nil, err
	}
	return gen.ReportLiveStream200JSONResponse{Success: true, Message: ptr(messageStreamReported)}, nil
}
