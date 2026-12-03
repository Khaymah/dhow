package main

import (
	"context"
	"net/http"
	"sync"
	"time"
)

type wave struct {
	Statuses []int
	Latency  Latencies
	Wall     time.Duration
	NoCookie int
}

func (w *loadWorld) signInWave(ctx context.Context, count int, password string) wave {
	var out wave
	var mu sync.Mutex
	var wg sync.WaitGroup
	start := time.Now()
	for i := range count {
		wg.Go(func() {
			r := w.send(ctx, request{
				Method: http.MethodPost, Path: "/api/v1/sessions", IP: clientIP(i),
				Body: map[string]string{"Email": w.Members[i], "Password": password},
			})
			mu.Lock()
			defer mu.Unlock()
			out.Statuses = append(out.Statuses, r.Status)
			out.Latency = append(out.Latency, r.Took)
			if r.Status == http.StatusOK && len(r.Header.Values("Set-Cookie")) == 0 {
				out.NoCookie++
			}
		})
	}
	wg.Wait()
	out.Wall = time.Since(start)
	return out
}

func runLogin(ctx context.Context, w *loadWorld, res *ScenarioResult) {
	count := w.Scale.LoginWave
	good := w.signInWave(ctx, count, w.Password)
	goodCounts := StatusCounts(good.Statuses)
	res.Check("a wave of correct sign-ins answers 200, 429 or 503", len(Unexpected(goodCounts, http.StatusOK, http.StatusTooManyRequests, http.StatusServiceUnavailable)) == 0, "%s", FormatCounts(goodCounts))
	res.Check("every accepted sign-in sets a session cookie", good.NoCookie == 0, "%d without a cookie", good.NoCookie)
	res.Check("most correct sign-ins are accepted", goodCounts[http.StatusOK] >= count/2, "%d of %d accepted", goodCounts[http.StatusOK], count)
	res.Metric("sign-ins in the wave", "requests", float64(count))
	res.Metric("sign-in wave wall time", "s", good.Wall.Seconds())
	res.Metric("sign-in wave rate", "per second", Ratio(float64(count), good.Wall.Seconds()))
	res.Metric("sign-in p50", "ms", good.Latency.Millis(0.50))
	res.Metric("sign-in p99", "ms", good.Latency.Millis(0.99))
	bad := w.signInWave(ctx, count, "wrong-"+w.Password)
	badCounts := StatusCounts(bad.Statuses)
	res.Check("a wave of wrong passwords is refused, never accepted", badCounts[http.StatusOK] == 0 && len(Unexpected(badCounts, http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusServiceUnavailable)) == 0, "%s", FormatCounts(badCounts))
	res.Metric("wrong-password wave wall time", "s", bad.Wall.Seconds())
	res.Metric("wrong-password p50", "ms", bad.Latency.Millis(0.50))
	res.Metric("wrong-password p99", "ms", bad.Latency.Millis(0.99))
}
