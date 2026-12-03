package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	probeRequests   = 60
	probeGap        = 100 * time.Millisecond
	settleAfter     = 3 * time.Second
	memberWorkers   = 8
	protectedSuffix = "_test"
	loadSuffix      = "_load"
)

type request struct {
	Method  string
	Path    string
	Session *Session
	IP      string
	Header  http.Header
	Body    any
	Raw     io.Reader
	Length  int64
}

type reply struct {
	Status int
	Header http.Header
	Body   []byte
	Took   time.Duration
	Code   string
	Err    error
}

func (r reply) Decode(into any) error {
	var env envelope
	if err := json.Unmarshal(r.Body, &env); err != nil {
		return fmt.Errorf("decode the envelope: %w", err)
	}
	if len(env.Data) == 0 {
		return errors.New("the answer has no data")
	}
	return json.Unmarshal(env.Data, into)
}

func (r reply) Failure() error {
	if r.Err != nil {
		return r.Err
	}
	if r.Status >= http.StatusBadRequest {
		return fmt.Errorf("status %d %s", r.Status, r.Code)
	}
	return nil
}

type loadWorld struct {
	Srv       *localServer
	Authority *authority
	HC        *http.Client
	API       *API
	Scale     loadScale
	Opts      loadOptions
	Org       string
	Owner     Session
	Password  string
	Members   []string
	Admins    int
	mu        sync.Mutex
	sessions  map[int]*Session
}

func (w *loadWorld) send(ctx context.Context, r request) reply {
	var body io.Reader = http.NoBody
	length := int64(0)
	switch {
	case r.Raw != nil:
		body, length = r.Raw, r.Length
	case r.Body != nil:
		raw, err := json.Marshal(r.Body)
		if err != nil {
			return reply{Err: err}
		}
		body, length = bytes.NewReader(raw), int64(len(raw))
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, w.Srv.BaseURL()+r.Path, body)
	if err != nil {
		return reply{Err: err}
	}
	if r.Raw != nil || r.Body != nil {
		req.ContentLength = length
	}
	for k, v := range r.Header {
		req.Header[k] = v
	}
	req.Header.Set("Accept-Language", "en")
	if r.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		req.Header.Set("Origin", publicURL)
	}
	ip := r.IP
	if ip == "" && r.Session != nil {
		ip = r.Session.IP
	}
	if ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
	}
	if r.Session != nil && r.Session.Cookie != "" {
		req.Header.Set("Cookie", sessionCookie+"="+r.Session.Cookie)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			req.Header.Set("X-CSRF-Token", r.Session.CSRF)
		}
	}
	start := time.Now()
	res, err := w.HC.Do(req)
	if err != nil {
		return reply{Err: err, Took: time.Since(start)}
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	out := reply{Status: res.StatusCode, Header: res.Header, Body: raw, Took: time.Since(start), Err: err}
	if res.StatusCode >= http.StatusBadRequest {
		var env envelope
		if json.Unmarshal(raw, &env) == nil && env.Error != nil {
			out.Code = env.Error.Code
		}
	}
	return out
}

func (w *loadWorld) orgPath(rest string) string { return "/api/v1/organizations/" + w.Org + rest }

func (w *loadWorld) Session(ctx context.Context, member int) (*Session, error) {
	w.mu.Lock()
	if s, ok := w.sessions[member]; ok {
		w.mu.Unlock()
		return s, nil
	}
	w.mu.Unlock()
	s, err := w.API.SignIn(ctx, w.Members[member], w.Password, clientIP(member))
	if err != nil {
		return nil, fmt.Errorf("sign in member %d: %w", member, err)
	}
	w.mu.Lock()
	w.sessions[member] = &s
	w.mu.Unlock()
	return &s, nil
}

func databaseName(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse the database URL: %w", err)
	}
	return strings.TrimPrefix(u.Path, "/"), nil
}

func guardedDatabase(rawURL string) error {
	name, err := databaseName(rawURL)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(name, protectedSuffix) && !strings.HasSuffix(name, loadSuffix) {
		return fmt.Errorf("the load tests empty their database, so its name must end in %q or %q, and %q does not", protectedSuffix, loadSuffix, name)
	}
	return nil
}

func resetDatabase(ctx context.Context, rawURL string) error {
	if err := guardedDatabase(rawURL); err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, rawURL)
	if err != nil {
		return fmt.Errorf("connect to the database: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public`); err != nil {
		return fmt.Errorf("empty the database: %w", err)
	}
	return nil
}

func (w *loadWorld) prepare(ctx context.Context, members, admins int) error {
	token, err := w.Srv.SetupToken(ctx)
	if err != nil {
		return err
	}
	password, err := randomHex(16)
	if err != nil {
		return err
	}
	if w.Org, err = w.API.Setup(ctx, token, ownerEmail, password); err != nil {
		return fmt.Errorf("setup: %w", err)
	}
	if w.Owner, err = w.API.SignIn(ctx, ownerEmail, password, "198.19.0.1"); err != nil {
		return fmt.Errorf("owner sign-in: %w", err)
	}
	w.Password, w.Admins = password, admins
	w.Members = make([]string, members)
	errs := make([]error, members)
	var wg sync.WaitGroup
	slots := make(chan struct{}, memberWorkers)
	for i := range members {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			email := "member" + strconv.Itoa(i) + "@bench.test"
			role := "developer"
			if i < admins {
				role = "admin"
			}
			w.Members[i] = email
			errs[i] = w.API.AddMember(ctx, &w.Owner, w.Org, email, role, password)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (w *loadWorld) ProbeOnce(ctx context.Context) reply {
	return w.send(ctx, request{Method: http.MethodGet, Path: "/api/v1/me", Session: &w.Owner})
}

type probeResult struct {
	Latency  Latencies
	Statuses []int
}

func (p probeResult) Bad() []int {
	return Unexpected(StatusCounts(p.Statuses), http.StatusOK, http.StatusTooManyRequests, http.StatusServiceUnavailable)
}

func (w *loadWorld) probeN(ctx context.Context, n int) probeResult {
	var out probeResult
	for range n {
		r := w.ProbeOnce(ctx)
		out.Statuses = append(out.Statuses, r.Status)
		if r.Status == http.StatusOK {
			out.Latency = append(out.Latency, r.Took)
		}
		if sleep(ctx, probeGap) != nil {
			break
		}
	}
	return out
}

func (w *loadWorld) probeUntilDone(ctx context.Context) probeResult {
	var out probeResult
	for ctx.Err() == nil {
		r := w.ProbeOnce(ctx)
		if ctx.Err() != nil {
			break
		}
		out.Statuses = append(out.Statuses, r.Status)
		if r.Status == http.StatusOK {
			out.Latency = append(out.Latency, r.Took)
		}
		if sleep(ctx, probeGap) != nil {
			break
		}
	}
	return out
}

func (w *loadWorld) measure(ctx context.Context, name string, body func(context.Context, *ScenarioResult)) ScenarioResult {
	res := ScenarioResult{Name: name, Scale: w.Opts.Scale}
	started := time.Now()
	baseline := w.probeN(ctx, probeRequests)
	rssBefore, _, memErr := w.Srv.Memory()
	cpuBefore, _ := w.Srv.CPUSeconds()
	errorsBefore := w.Srv.ErrorLines()
	probeCtx, stopProbe := context.WithCancel(ctx)
	probed := make(chan probeResult, 1)
	go func() { probed <- w.probeUntilDone(probeCtx) }()
	body(ctx, &res)
	stopProbe()
	during := <-probed
	_ = sleep(ctx, settleAfter)
	res.Seconds = time.Since(started).Seconds()
	w.report(&res, baseline, during, rssBefore, cpuBefore, errorsBefore, memErr)
	return res
}

func (w *loadWorld) report(res *ScenarioResult, baseline, during probeResult, rssBefore uint64, cpuBefore float64, errorsBefore int, memErr error) {
	before99, during99 := baseline.Latency.Millis(0.99), during.Latency.Millis(0.99)
	res.Metric("normal API p50 before", "ms", baseline.Latency.Millis(0.50))
	res.Metric("normal API p99 before", "ms", before99)
	res.Metric("normal API p50 during", "ms", during.Latency.Millis(0.50))
	res.Metric("normal API p99 during", "ms", during99)
	if len(during.Latency) > 0 && before99 > 0 {
		res.Limited("normal API p99 during / before", "x", Ratio(during99, before99), latencyRatioLimit)
	}
	res.Check("normal API answered only 200, 429 or 503 during the load", len(during.Bad()) == 0 && len(baseline.Bad()) == 0,
		"before %s; during %s", FormatCounts(StatusCounts(baseline.Statuses)), FormatCounts(StatusCounts(during.Statuses)))
	if err := w.Srv.Alive(); err != nil {
		res.Check("the server is still running", false, "%v", err)
		return
	}
	signs := w.Srv.CrashSigns()
	res.Check("the server log has no panic or crash trace", len(signs) == 0, "found %v", signs)
	rssAfter, hwm, err := w.Srv.Memory()
	if err == nil && memErr == nil {
		res.Metric("server memory before", "MiB", float64(rssBefore)/(1<<20))
		res.Metric("server memory after", "MiB", float64(rssAfter)/(1<<20))
		res.Metric("server memory peak so far", "MiB", float64(hwm)/(1<<20))
		res.Limited("server memory after / before", "x", Ratio(float64(rssAfter), float64(rssBefore)), memoryRatioLimit)
	}
	if cpu, err := w.Srv.CPUSeconds(); err == nil {
		res.Metric("server CPU time used", "s", cpu-cpuBefore)
	}
	res.Metric("server ERROR log lines", "lines", float64(w.Srv.ErrorLines()-errorsBefore))
}
