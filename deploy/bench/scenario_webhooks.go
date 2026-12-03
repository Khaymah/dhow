package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	headerSignature = "X-Dhow-Signature"
	headerDelivery  = "X-Dhow-Delivery"
	webhookRef      = "refs/heads/main"
	cloneURLFormat  = "https://git.example.test/bench/repo%d.git"
	netsPerOctet    = 250
)

type hook struct {
	Path   string
	Secret string
}

type hit struct {
	Status int
	Code   string
	Took   time.Duration
}

type floodResult struct {
	Hits []hit
	Wall time.Duration
}

func (f floodResult) Statuses() []int {
	out := make([]int, len(f.Hits))
	for i, h := range f.Hits {
		out[i] = h.Status
	}
	return out
}

func (f floodResult) Latency(match func(hit) bool) Latencies {
	var out Latencies
	for _, h := range f.Hits {
		if match(h) {
			out = append(out, h.Took)
		}
	}
	return out
}

func signDhow(secret string, unix int64, body []byte) string {
	stamp := strconv.FormatInt(unix, 10)
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(stamp))
	h.Write([]byte("."))
	h.Write(body)
	return "t=" + stamp + ",v1=" + hex.EncodeToString(h.Sum(nil))
}

func hookClientIP(i int) string {
	return fmt.Sprintf("10.%d.%d.%d", i/(netsPerOctet*netsPerOctet)%netsPerOctet, i/netsPerOctet%netsPerOctet, i%netsPerOctet+1)
}

func webhookBody(n int) []byte {
	return []byte(`{"Ref":"` + webhookRef + `","Sha":"` + fmt.Sprintf("%040x", n+1) + `"}`)
}

func (w *loadWorld) createHooks(ctx context.Context, count int) ([]hook, error) {
	hooks := make([]hook, 0, count)
	for i := range count {
		r := w.send(ctx, request{
			Method: http.MethodPost, Path: w.orgPath("/projects"), Session: &w.Owner,
			Body: map[string]string{"Name": "Hook " + strconv.Itoa(i), "Slug": "hook-" + strconv.Itoa(i)},
		})
		if err := r.Failure(); err != nil {
			return nil, fmt.Errorf("create project %d: %w", i, err)
		}
		var project struct{ ID string }
		if err := r.Decode(&project); err != nil {
			return nil, fmt.Errorf("read project %d: %w", i, err)
		}
		if project.ID == "" {
			return nil, fmt.Errorf("create project %d: no id in the answer", i)
		}
		link := w.send(ctx, request{
			Method: http.MethodPut, Path: w.orgPath("/projects/" + project.ID + "/repository"), Session: &w.Owner,
			Body: map[string]string{"CloneUrl": fmt.Sprintf(cloneURLFormat, i)},
		})
		if err := link.Failure(); err != nil {
			return nil, fmt.Errorf("link the repository of project %d: %w", i, err)
		}
		var linked struct {
			Repository    struct{ WebhookURL string }
			WebhookSecret string
		}
		if err := link.Decode(&linked); err != nil {
			return nil, fmt.Errorf("read the repository of project %d: %w", i, err)
		}
		if linked.WebhookSecret == "" || linked.Repository.WebhookURL == "" {
			return nil, fmt.Errorf("link the repository of project %d: no webhook in the answer", i)
		}
		u, err := url.Parse(linked.Repository.WebhookURL)
		if err != nil {
			return nil, fmt.Errorf("the webhook address of project %d: %w", i, err)
		}
		hooks = append(hooks, hook{Path: u.Path, Secret: linked.WebhookSecret})
	}
	return hooks, nil
}

func (w *loadWorld) deliver(ctx context.Context, h hook, n int, delivery, signSecret string) hit {
	body := webhookBody(n)
	header := http.Header{
		headerSignature: {signDhow(signSecret, time.Now().Unix(), body)},
		headerDelivery:  {delivery},
	}
	r := w.send(ctx, request{Method: http.MethodPost, Path: h.Path, IP: hookClientIP(n), Header: header, Raw: bytes.NewReader(body), Length: int64(len(body))})
	return hit{Status: r.Status, Code: r.Code, Took: r.Took}
}

func (w *loadWorld) flood(ctx context.Context, hooks []hook, total, concurrent int, tag string, wrong bool) floodResult {
	out := floodResult{Hits: make([]hit, total)}
	next := make(chan int)
	var wg sync.WaitGroup
	start := time.Now()
	for range concurrent {
		wg.Go(func() {
			for i := range next {
				h := hooks[i%len(hooks)]
				secret := h.Secret
				if wrong {
					secret = "wrong-" + h.Secret
				}
				out.Hits[i] = w.deliver(ctx, h, i, fmt.Sprintf("%s-%d", tag, i), secret)
			}
		})
	}
	for i := range total {
		select {
		case next <- i:
		case <-ctx.Done():
		}
	}
	close(next)
	wg.Wait()
	out.Wall = time.Since(start)
	return out
}

func runWebhooks(ctx context.Context, w *loadWorld, res *ScenarioResult) {
	hooks, err := w.createHooks(ctx, w.Scale.WebhookHooks)
	if err != nil {
		res.Problem = err.Error()
		return
	}
	tag := "load" + strconv.FormatInt(time.Now().Unix(), 36)
	good := w.flood(ctx, hooks, w.Scale.WebhookRequests, w.Scale.WebhookConcurrent, tag+"-ok", false)
	replay := w.deliver(ctx, hooks[0], 0, tag+"-ok-0", hooks[0].Secret)
	bad := w.flood(ctx, hooks, w.Scale.WebhookRequests, w.Scale.WebhookConcurrent, tag+"-bad", true)
	judgeWebhooks(res, good, bad, replay)
}

func judgeWebhooks(res *ScenarioResult, good, bad floodResult, replay hit) {
	goodCounts, badCounts := StatusCounts(good.Statuses()), StatusCounts(bad.Statuses())
	res.Check("signed webhooks answer 202, 429 or 503", len(Unexpected(goodCounts, http.StatusAccepted, http.StatusTooManyRequests, http.StatusServiceUnavailable)) == 0, "%s", FormatCounts(goodCounts))
	res.Check("some signed webhooks are accepted", goodCounts[http.StatusAccepted] > 0, "%d accepted of %d", goodCounts[http.StatusAccepted], len(good.Hits))
	refusals := 0
	for status, n := range badCounts {
		if status >= http.StatusBadRequest && status < http.StatusInternalServerError || status == http.StatusServiceUnavailable {
			refusals += n
		}
	}
	res.Check("webhooks with a wrong signature are all refused", refusals == len(bad.Hits), "%s", FormatCounts(badCounts))
	res.Check("a repeated delivery id is answered as a duplicate, not run twice", replay.Status == http.StatusOK || replay.Status == http.StatusTooManyRequests, "answered %d %s", replay.Status, replay.Code)
	accepted := good.Latency(func(h hit) bool { return h.Status == http.StatusAccepted })
	rejected := bad.Latency(func(h hit) bool { return h.Status != http.StatusTooManyRequests && h.Status >= http.StatusBadRequest })
	limited := bad.Latency(func(h hit) bool { return h.Status == http.StatusTooManyRequests })
	res.Metric("signed requests sent", "requests", float64(len(good.Hits)))
	res.Metric("signed requests accepted (202)", "requests", float64(goodCounts[http.StatusAccepted]))
	res.Metric("signed requests rate limited (429)", "requests", float64(goodCounts[http.StatusTooManyRequests]))
	res.Metric("accepted rate", "per second", Ratio(float64(len(good.Hits)), good.Wall.Seconds()))
	res.Metric("accepted p50", "ms", accepted.Millis(0.50))
	res.Metric("accepted p99", "ms", accepted.Millis(0.99))
	res.Metric("wrong-signature requests sent", "requests", float64(len(bad.Hits)))
	res.Metric("wrong-signature refused by signature (4xx)", "requests", float64(len(rejected)))
	res.Metric("wrong-signature rate limited (429)", "requests", float64(len(limited)))
	res.Metric("wrong-signature rate", "per second", Ratio(float64(len(bad.Hits)), bad.Wall.Seconds()))
	res.Metric("refused p50", "ms", rejected.Millis(0.50))
	res.Metric("refused p99", "ms", rejected.Millis(0.99))
	res.Metric("rate limited p50", "ms", limited.Millis(0.50))
	if len(accepted) > 0 && len(rejected) > 0 {
		res.Limited("refused p50 / accepted p50", "x", Ratio(rejected.Millis(0.50), accepted.Millis(0.50)), cheapRefusalLimit)
	}
}
