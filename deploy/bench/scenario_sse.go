package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	ssePerUserMax   = 5
	sseOrgShare     = 10
	sseOrgFloor     = 10
	sseHold         = 5 * time.Second
	sseFreeWait     = 3 * time.Second
	sseDrainBuffer  = 4096
	sseAcceptHeader = "text/event-stream"
)

func sseOrgCap(maxStreams int) int { return max(sseOrgFloor, maxStreams/sseOrgShare) }

func sseExpectedAccepted(users, maxStreams int) int {
	return min(users*ssePerUserMax, sseOrgCap(maxStreams))
}

type sseOpen struct {
	User   int
	Status int
	Code   string
	Retry  string
	Took   time.Duration
}

func (w *loadWorld) openStream(ctx context.Context, s *Session, hold *sync.WaitGroup) sseOpen {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.Srv.BaseURL()+w.orgPath("/events"), http.NoBody)
	if err != nil {
		return sseOpen{}
	}
	req.Header.Set("Accept", sseAcceptHeader)
	req.Header.Set("Cookie", sessionCookie+"="+s.Cookie)
	req.Header.Set("X-Forwarded-For", s.IP)
	start := time.Now()
	res, err := w.HC.Do(req)
	if err != nil {
		return sseOpen{Took: time.Since(start)}
	}
	out := sseOpen{Status: res.StatusCode, Took: time.Since(start), Retry: res.Header.Get("Retry-After")}
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, sseDrainBuffer))
		_ = res.Body.Close()
		out.Code = errorCodeOf(raw)
		return out
	}
	hold.Go(func() {
		defer func() { _ = res.Body.Close() }()
		_, _ = io.Copy(io.Discard, res.Body)
	})
	return out
}

func errorCodeOf(raw []byte) string {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Error == nil {
		return ""
	}
	return env.Error.Code
}

func runSSE(ctx context.Context, w *loadWorld, res *ScenarioResult) {
	users, attempts := w.Scale.SSEUsers, w.Scale.SSEAttempts
	sessions := make([]*Session, users)
	for i := range users {
		s, err := w.Session(ctx, i)
		if err != nil {
			res.Problem = err.Error()
			return
		}
		sessions[i] = s
	}
	holdCtx, release := context.WithCancel(ctx)
	defer release()
	var hold sync.WaitGroup
	var mu sync.Mutex
	var opens []sseOpen
	var wg sync.WaitGroup
	for i := range users {
		wg.Go(func() {
			for range attempts {
				o := w.openStream(holdCtx, sessions[i], &hold)
				o.User = i
				mu.Lock()
				opens = append(opens, o)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	_ = sleep(ctx, sseHold)
	release()
	hold.Wait()
	_ = sleep(ctx, sseFreeWait)
	againCtx, closeAgain := context.WithCancel(ctx)
	again := w.openStream(againCtx, sessions[0], &hold)
	closeAgain()
	hold.Wait()
	judgeSSE(res, w.Scale, opens, again)
}

func judgeSSE(res *ScenarioResult, scale loadScale, opens []sseOpen, again sseOpen) {
	statuses := make([]int, len(opens))
	perUser := map[int]int{}
	var accepted, refusedNoCode, refusedNoRetry int
	var acceptLat, refuseLat Latencies
	for i, o := range opens {
		statuses[i] = o.Status
		if o.Status == http.StatusOK {
			accepted++
			perUser[o.User]++
			acceptLat = append(acceptLat, o.Took)
			continue
		}
		refuseLat = append(refuseLat, o.Took)
		if o.Code == "" {
			refusedNoCode++
		}
		if o.Retry == "" {
			refusedNoRetry++
		}
	}
	counts := StatusCounts(statuses)
	worst := 0
	for _, n := range perUser {
		worst = max(worst, n)
	}
	want := sseExpectedAccepted(scale.SSEUsers, scale.SSEMaxStreams)
	res.Check("every open answered 200, 429 or 503", len(Unexpected(counts, http.StatusOK, http.StatusTooManyRequests, http.StatusServiceUnavailable)) == 0, "%s", FormatCounts(counts))
	res.Check("no user holds more than the per-user limit", worst <= ssePerUserMax, "the most streams one user held was %d, the limit is %d", worst, ssePerUserMax)
	res.Check("the organization holds no more than its share", accepted <= sseOrgCap(scale.SSEMaxStreams), "%d streams accepted, the organization limit is %d (DHOW_SSE_MAX_STREAMS=%d)", accepted, sseOrgCap(scale.SSEMaxStreams), scale.SSEMaxStreams)
	res.Check("the limits are used in full", accepted == want, "%d streams accepted, %d expected from %d users", accepted, want, scale.SSEUsers)
	res.Check("every refusal has an error code", refusedNoCode == 0, "%d refusals without a code", refusedNoCode)
	res.Check("a slot is free again after the streams close", again.Status == http.StatusOK, "the next open answered %d %s", again.Status, again.Code)
	res.Metric("stream opens tried", "opens", float64(len(opens)))
	res.Metric("streams accepted", "streams", float64(accepted))
	res.Metric("streams refused", "streams", float64(len(opens)-accepted))
	res.Metric("refusals without Retry-After", "refusals", float64(refusedNoRetry))
	res.Metric("open accepted p99", "ms", acceptLat.Millis(0.99))
	res.Metric("open refused p99", "ms", refuseLat.Millis(0.99))
}
