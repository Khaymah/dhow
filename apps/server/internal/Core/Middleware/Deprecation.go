package middleware

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	HeaderDeprecation = "Deprecation"
	HeaderSunset      = "Sunset"
	HeaderLink        = "Link"

	deprecationRel = "deprecation"
	usageWindow    = time.Hour
	maxUsageKeys   = 10_000
)

type DeprecatedOperation struct {
	Method       string
	Path         string
	DeprecatedAt time.Time
	Sunset       time.Time
	Link         string
}

func (o DeprecatedOperation) Key() string { return o.Method + " " + o.Path }

type DeprecationRecorder func(ctx context.Context, op DeprecatedOperation)

type Deprecations struct {
	operations map[string]DeprecatedOperation
	record     DeprecationRecorder
	now        func() time.Time

	mu   sync.Mutex
	seen map[usageKey]time.Time
}

type usageKey struct {
	token uuid.UUID
	op    string
}

func NewDeprecations(operations []DeprecatedOperation, record DeprecationRecorder, now func() time.Time) *Deprecations {
	if now == nil {
		now = time.Now
	}
	byKey := make(map[string]DeprecatedOperation, len(operations))
	for _, op := range operations {
		byKey[op.Key()] = op
	}
	return &Deprecations{operations: byKey, record: record, now: now, seen: map[usageKey]time.Time{}}
}

func (d *Deprecations) Apply(w http.ResponseWriter, method, path string) (DeprecatedOperation, bool) {
	if d == nil {
		return DeprecatedOperation{}, false
	}
	op, ok := d.operations[method+" "+path]
	if !ok {
		return DeprecatedOperation{}, false
	}
	h := w.Header()
	h.Set(HeaderDeprecation, "@"+strconv.FormatInt(op.DeprecatedAt.Unix(), 10))
	h.Set(HeaderSunset, op.Sunset.UTC().Format(http.TimeFormat))
	h.Add(HeaderLink, "<"+op.Link+`>; rel="`+deprecationRel+`"`)
	return op, true
}

func (d *Deprecations) CountToken(ctx context.Context, token uuid.UUID, op DeprecatedOperation) {
	if d == nil || d.record == nil || token == uuid.Nil {
		return
	}
	if !d.firstInWindow(token, op) {
		return
	}
	d.record(ctx, op)
}

func (d *Deprecations) firstInWindow(token uuid.UUID, op DeprecatedOperation) bool {
	now := d.now()
	key := usageKey{token: token, op: op.Key()}
	d.mu.Lock()
	defer d.mu.Unlock()
	if last, ok := d.seen[key]; ok && now.Sub(last) < usageWindow {
		return false
	}
	if len(d.seen) >= maxUsageKeys {
		for k, at := range d.seen {
			if now.Sub(at) >= usageWindow {
				delete(d.seen, k)
			}
		}
		if len(d.seen) >= maxUsageKeys {
			clear(d.seen)
		}
	}
	d.seen[key] = now
	return true
}
