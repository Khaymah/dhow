package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"connectrpc.com/connect"
)

const (
	registerWorkers   = 16
	jobCreators       = 8
	runnerJobWait     = 5 * time.Minute
	runnerBackoff     = time.Second
	runnerCheckedJobs = 10
	hotRunnerBucket   = 50
	probeBeforeHot    = 30
)

type leaseStats struct {
	mu        sync.Mutex
	created   map[string]time.Time
	leasedAt  map[string]time.Time
	leases    map[string]int
	completed int
	badSig    int
	codes     map[connect.Code]int
	failures  []string
	refused   int
	connected []time.Time
}

func newLeaseStats() *leaseStats {
	return &leaseStats{
		created: map[string]time.Time{}, leasedAt: map[string]time.Time{}, leases: map[string]int{}, codes: map[connect.Code]int{},
	}
}

func (s *leaseStats) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.codes[connect.CodeOf(err)]++
	if len(s.failures) < errorKinds {
		s.failures = append(s.failures, err.Error())
	}
}

func (s *leaseStats) refusedAuth() {
	s.mu.Lock()
	s.refused++
	s.mu.Unlock()
}

func (s *leaseStats) connect(ctx context.Context, r *fakeRunner) bool {
	for ctx.Err() == nil {
		_, err := r.bearer(ctx)
		if err == nil {
			s.mu.Lock()
			s.connected = append(s.connected, time.Now())
			s.mu.Unlock()
			return true
		}
		if ctx.Err() != nil {
			break
		}
		if connect.CodeOf(err) == connect.CodeUnauthenticated {
			s.refusedAuth()
		} else {
			s.fail(err)
		}
		if sleep(ctx, runnerBackoff) != nil {
			break
		}
	}
	return false
}

func (s *leaseStats) leased(g *grant) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leases[g.JobID]++
	s.leasedAt[g.JobID] = time.Now()
	if !g.Signed {
		s.badSig++
	}
}

func (s *leaseStats) done() {
	s.mu.Lock()
	s.completed++
	s.mu.Unlock()
}

func (s *leaseStats) finished() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.completed
}

func (s *leaseStats) loop(ctx context.Context, r *fakeRunner) {
	if !s.connect(ctx, r) {
		return
	}
	for ctx.Err() == nil {
		g, err := r.Lease(ctx, leaseWaitSeconds)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.fail(err)
			if sleep(ctx, runnerBackoff) != nil {
				return
			}
			continue
		}
		if g == nil {
			continue
		}
		s.leased(g)
		if err := r.Finish(ctx, g); err != nil {
			if ctx.Err() == nil {
				s.fail(err)
			}
			continue
		}
		s.done()
	}
}

func (w *loadWorld) registerRunners(ctx context.Context, clients runnerClients, count int) ([]*fakeRunner, error) {
	runners := make([]*fakeRunner, count)
	errs := make([]error, count)
	slots := make(chan struct{}, registerWorkers)
	var wg sync.WaitGroup
	for i := range count {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			token, err := w.API.RegistrationToken(ctx, &w.Owner, w.Org)
			if err != nil {
				errs[i] = err
				return
			}
			runners[i], errs[i] = registerFakeRunner(ctx, clients, publicURL, token, "load-"+strconv.Itoa(i))
		})
	}
	wg.Wait()
	return runners, errors.Join(errs...)
}

type hotResult struct {
	Calls     int
	Throttled int
	Other     int
	Wall      time.Duration
}

func hammer(ctx context.Context, r *fakeRunner, d time.Duration) hotResult {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	var out hotResult
	start := time.Now()
	for ctx.Err() == nil {
		_, err := r.Lease(ctx, 0)
		if ctx.Err() != nil {
			break
		}
		out.Calls++
		switch {
		case err == nil:
		case connect.CodeOf(err) == connect.CodeResourceExhausted:
			out.Throttled++
		default:
			out.Other++
		}
	}
	out.Wall = time.Since(start)
	return out
}

func (w *loadWorld) feedJobs(ctx context.Context, s *Session, stats *leaseStats, jobs int) ([]string, error) {
	ids := make([]string, jobs)
	errs := make([]error, jobs)
	slots := make(chan struct{}, jobCreators)
	var wg sync.WaitGroup
	for i := range jobs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			began := time.Now()
			ids[i], errs[i] = w.createJob(ctx, s, "lease-"+strconv.Itoa(i))
			stats.mu.Lock()
			stats.created[ids[i]] = began
			stats.mu.Unlock()
		})
	}
	wg.Wait()
	return ids, errors.Join(errs...)
}

func runRunners(ctx context.Context, w *loadWorld, res *ScenarioResult) {
	count, jobs := w.Scale.RunnerCount, w.Scale.RunnerJobs
	transport := &http.Transport{MaxIdleConnsPerHost: count + registerWorkers, MaxConnsPerHost: 0}
	clients := newRunnerClients(&http.Client{Transport: transport}, w.Srv.BaseURL())
	started := time.Now()
	runners, err := w.registerRunners(ctx, clients, count+1)
	if err != nil {
		res.Problem = "register the runners: " + err.Error()
		return
	}
	registerWall := time.Since(started)
	admin, err := w.Session(ctx, 0)
	if err != nil {
		res.Problem = err.Error()
		return
	}
	stats := newLeaseStats()
	loopCtx, stop := context.WithCancel(ctx)
	loopStart := time.Now()
	var loops sync.WaitGroup
	for _, r := range runners[:count] {
		loops.Go(func() { stats.loop(loopCtx, r) })
	}
	fed := time.Now()
	ids, err := w.feedJobs(ctx, admin, stats, jobs)
	if err != nil {
		stop()
		loops.Wait()
		res.Problem = "create the jobs: " + err.Error()
		return
	}
	for deadline := time.Now().Add(runnerJobWait); stats.finished() < jobs && time.Now().Before(deadline); {
		if sleep(ctx, runnerBackoff) != nil {
			break
		}
	}
	drain := time.Since(fed)
	hot := w.hotRunner(ctx, runners[count], res)
	stop()
	loops.Wait()
	states := w.sampleStates(ctx, admin, ids)
	judgeRunners(res, stats, ids, states, hot, registerWall, drain, count, loopStart)
}

func (w *loadWorld) hotRunner(ctx context.Context, r *fakeRunner, res *ScenarioResult) hotResult {
	before := w.probeN(ctx, probeBeforeHot)
	probeCtx, stop := context.WithCancel(ctx)
	during := make(chan probeResult, 1)
	go func() { during <- w.probeUntilDone(probeCtx) }()
	hot := hammer(ctx, r, w.Scale.HotRunnerFor)
	stop()
	p := <-during
	res.Metric("normal API p99 before the hot runner", "ms", before.Latency.Millis(0.99))
	res.Metric("normal API p99 while one runner hammers Lease", "ms", p.Latency.Millis(0.99))
	res.Check("normal API answered only 200, 429 or 503 while one runner hammered Lease", len(p.Bad()) == 0, "%s", FormatCounts(StatusCounts(p.Statuses)))
	return hot
}

func (w *loadWorld) sampleStates(ctx context.Context, s *Session, ids []string) map[string]string {
	out := map[string]string{}
	for _, id := range ids[:min(runnerCheckedJobs, len(ids))] {
		r := w.send(ctx, request{Method: http.MethodGet, Path: w.orgPath("/jobs/" + id), Session: s})
		var d jobDetail
		if r.Failure() == nil && r.Decode(&d) == nil {
			out[id] = d.Job.State
		}
	}
	return out
}

func judgeRunners(res *ScenarioResult, st *leaseStats, ids []string, states map[string]string, hot hotResult, registerWall, drain time.Duration, count int, loopStart time.Time) {
	st.mu.Lock()
	defer st.mu.Unlock()
	twice, never := 0, 0
	var lat Latencies
	for _, id := range ids {
		switch n := st.leases[id]; {
		case n > 1:
			twice++
		case n == 0:
			never++
		}
		if at, ok := st.leasedAt[id]; ok {
			lat = append(lat, max(at.Sub(st.created[id]), 0))
		}
	}
	notSucceeded := 0
	for _, state := range states {
		if state != "succeeded" {
			notSucceeded++
		}
	}
	unexpected := 0
	for code, n := range st.codes {
		if code != connect.CodeResourceExhausted {
			unexpected += n
		}
	}
	var lastConnected time.Time
	for _, at := range st.connected {
		if at.After(lastConnected) {
			lastConnected = at
		}
	}
	res.Check("every runner connects", len(st.connected) == count, "%d of %d runners authenticated", len(st.connected), count)
	res.Check("every job is leased once", twice == 0 && never == 0 && len(ids) > 0, "%d jobs, %d leased twice, %d never leased", len(ids), twice, never)
	res.Check("every leased job completes", st.completed == len(ids), "%d of %d completed", st.completed, len(ids))
	res.Check("every lease grant is signed by the server key", st.badSig == 0, "%d bad signatures", st.badSig)
	res.Check("the server reports the sampled jobs as succeeded", len(states) > 0 && notSucceeded == 0, "%d of %d sampled jobs are not succeeded", notSucceeded, len(states))
	res.Check("runner calls fail only with RESOURCE_EXHAUSTED", unexpected == 0, "%d other failures: %v", unexpected, st.failures)
	res.Check("the hot runner is never answered with a server error", hot.Other == 0, "%d calls failed with another code", hot.Other)
	res.Metric("runners registered", "runners", float64(count))
	res.Metric("time until every runner was connected", "s", lastConnected.Sub(loopStart).Seconds())
	res.Metric("authentications refused with INVALID_RUNNER_CREDENTIALS", "calls", float64(st.refused))
	res.Metric("registration wall time", "s", registerWall.Seconds())
	res.Metric("jobs leased and completed", "jobs", float64(st.completed))
	res.Metric("time from the first job to the last completion", "s", drain.Seconds())
	res.Metric("jobs per second", "per second", Ratio(float64(st.completed), drain.Seconds()))
	res.Metric("lease latency p50", "ms", lat.Millis(0.50))
	res.Metric("lease latency p99", "ms", lat.Millis(0.99))
	res.Metric("runner calls answered RESOURCE_EXHAUSTED", "calls", float64(st.codes[connect.CodeResourceExhausted]))
	rate := Ratio(float64(hot.Calls), hot.Wall.Seconds())
	res.Metric("hot runner Lease calls", "calls", float64(hot.Calls))
	res.Metric("hot runner Lease calls per second", "per second", rate)
	res.Metric("hot runner calls throttled", "calls", float64(hot.Throttled))
	if st.refused > 0 {
		res.Note("%d authentications with valid credentials were refused while %d runners from one address started together; they connected after retries (the per-address authentication throttle counts attempts in flight as failures)", st.refused, count)
	}
	switch {
	case hot.Throttled == 0 && rate > hotRunnerBucket:
		res.Note("one runner made %.0f Lease calls a second and none was throttled, so no per-runner token bucket is enforced (ADR-0042 lists 50 a second with a burst of 100)", rate)
	case hot.Throttled > 0:
		res.Note("one runner made %d Lease calls and %d were answered RESOURCE_EXHAUSTED: a per-runner limit is enforced", hot.Calls, hot.Throttled)
	default:
		res.Note("one runner made %.0f Lease calls a second, under the 50 a second of ADR-0042, so this machine could not show whether a limit exists", rate)
	}
}
