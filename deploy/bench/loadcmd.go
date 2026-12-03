package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	scaleFull        = "full"
	scaleSmall       = "small"
	envLoadDatabase  = "DHOW_LOAD_DATABASE_URL"
	loadClientConns  = 1024
	loadClientTimout = 5 * time.Minute
	memberFloor      = 8
)

type loadOptions struct {
	Server, Runner, DatabaseURL, Scenarios, Scale, Out, Work string
	Port, Runners, OutboxItems, LoginWave                    int
}

type loadScale struct {
	SSEUsers, SSEAttempts, SSEMaxStreams             int
	LogJobs, LogMaxBytes, LogDownloads               int
	WebhookHooks, WebhookRequests, WebhookConcurrent int
	ArtifactOrgs, ArtifactUploadsPerOrg              int
	ArtifactBytes                                    int
	OutboxItems                                      int
	OutboxWindow                                     time.Duration
	OutboxSlow                                       time.Duration
	RunnerCount, RunnerJobs                          int
	HotRunnerFor                                     time.Duration
	LoginWave                                        int
}

func scaleFor(name string) (loadScale, error) {
	switch name {
	case scaleFull:
		return loadScale{
			SSEUsers: 60, SSEAttempts: 6, SSEMaxStreams: 2000,
			LogJobs: 20, LogMaxBytes: 8 << 20, LogDownloads: 4,
			WebhookHooks: 4, WebhookRequests: 4000, WebhookConcurrent: 32,
			ArtifactOrgs: 5, ArtifactUploadsPerOrg: 4, ArtifactBytes: 1 << 20,
			OutboxItems: 10000, OutboxWindow: 90 * time.Second, OutboxSlow: 3 * time.Second,
			RunnerCount: 300, RunnerJobs: 600, HotRunnerFor: 15 * time.Second,
			LoginWave: 200,
		}, nil
	case scaleSmall:
		return loadScale{
			SSEUsers: 12, SSEAttempts: 6, SSEMaxStreams: 100,
			LogJobs: 4, LogMaxBytes: 1 << 20, LogDownloads: 2,
			WebhookHooks: 2, WebhookRequests: 200, WebhookConcurrent: 8,
			ArtifactOrgs: 3, ArtifactUploadsPerOrg: 3, ArtifactBytes: 1 << 20,
			OutboxItems: 500, OutboxWindow: 15 * time.Second, OutboxSlow: 2 * time.Second,
			RunnerCount: 30, RunnerJobs: 20, HotRunnerFor: 5 * time.Second,
			LoginWave: 20,
		}, nil
	}
	return loadScale{}, fmt.Errorf("unknown scale %q, want %q or %q", name, scaleFull, scaleSmall)
}

type scenario struct {
	Name    string
	Members func(loadScale) int
	Admins  func(loadScale) int
	Run     func(context.Context, *loadWorld, *ScenarioResult)
}

func scenarios() []scenario {
	none := func(loadScale) int { return 0 }
	return []scenario{
		{"sse", func(s loadScale) int { return s.SSEUsers }, none, runSSE},
		{"logs", func(s loadScale) int { return s.LogJobs }, func(s loadScale) int { return s.LogJobs }, runLogs},
		{"webhooks", none, none, runWebhooks},
		{"artifacts", none, none, runArtifacts},
		{"outbox", none, none, runOutbox},
		{"runners", func(s loadScale) int { return 1 }, func(s loadScale) int { return 1 }, runRunners},
		{"login", func(s loadScale) int { return s.LoginWave }, none, runLogin},
	}
}

func selectScenarios(list string) ([]scenario, error) {
	all := scenarios()
	if list == "" || list == "all" {
		return all, nil
	}
	var out []scenario
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		i := slices.IndexFunc(all, func(s scenario) bool { return s.Name == name })
		if i < 0 {
			names := make([]string, len(all))
			for j, s := range all {
				names[j] = s.Name
			}
			return nil, fmt.Errorf("unknown scenario %q, want one of %s", name, strings.Join(names, ", "))
		}
		out = append(out, all[i])
	}
	return out, nil
}

func memberPlan(chosen []scenario, scale loadScale) (members, admins int) {
	members = memberFloor
	for _, s := range chosen {
		members = max(members, s.Members(scale))
		admins = max(admins, s.Admins(scale))
	}
	return max(members, admins), admins
}

func parseLoadFlags(args []string) (loadOptions, error) {
	var o loadOptions
	fs := flag.NewFlagSet("load", flag.ContinueOnError)
	fs.StringVar(&o.Server, "server", "bin/dhow-server", "the dhow-server binary to start")
	fs.StringVar(&o.Runner, "runner", "bin/dhow-runner", "a dhow-runner built with -tags dhowtest, for the logs scenario")
	fs.StringVar(&o.DatabaseURL, "database-url", "", "an empty PostgreSQL 18 database whose name ends in _test or _load; the run empties it ("+envLoadDatabase+")")
	fs.StringVar(&o.Scenarios, "scenarios", "all", "a comma list of sse, logs, webhooks, artifacts, outbox, runners and login")
	fs.StringVar(&o.Scale, "scale", scaleFull, "full (the numbers in docs/requirements.md) or small (a few minutes, to prove the scenarios work)")
	fs.StringVar(&o.Out, "out", "bin/load/results.json", "where to write the results")
	fs.StringVar(&o.Work, "work", "bin/load/work", "a work directory")
	fs.IntVar(&o.Port, "port", 18400, "the port for the server")
	fs.IntVar(&o.Runners, "runners", 0, "fake runners in the runners scenario, instead of the scale's number")
	fs.IntVar(&o.OutboxItems, "outbox-items", 0, "notifications per receiver in the outbox scenario, instead of the scale's number")
	fs.IntVar(&o.LoginWave, "login-wave", 0, "sign-ins in the login wave, instead of the scale's number")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if o.DatabaseURL == "" {
		o.DatabaseURL = os.Getenv(envLoadDatabase)
	}
	if o.DatabaseURL == "" {
		return o, errors.New("-database-url or " + envLoadDatabase + " is required")
	}
	return o, nil
}

func machine() string {
	return fmt.Sprintf("%s/%s, %d CPUs, Go %s", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.Version())
}

func runLoad(ctx context.Context, args []string) error {
	o, err := parseLoadFlags(args)
	if err != nil {
		return err
	}
	scale, err := scaleFor(o.Scale)
	if err != nil {
		return err
	}
	if o.Runners > 0 {
		scale.RunnerCount = o.Runners
	}
	if o.OutboxItems > 0 {
		scale.OutboxItems = o.OutboxItems
	}
	if o.LoginWave > 0 {
		scale.LoginWave = o.LoginWave
	}
	chosen, err := selectScenarios(o.Scenarios)
	if err != nil {
		return err
	}
	if err := guardedDatabase(o.DatabaseURL); err != nil {
		return err
	}
	if o.Work, err = filepath.Abs(o.Work); err != nil {
		return err
	}
	if err := os.MkdirAll(o.Work, 0o700); err != nil {
		return err
	}
	rep := LoadReport{Date: today(), Scale: o.Scale, Machine: machine()}
	rep.Scenarios, err = executeLoad(ctx, o, scale, chosen)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(o.Out), 0o750); err != nil {
		return err
	}
	if err := rep.Write(o.Out); err != nil {
		return err
	}
	_, _ = os.Stdout.WriteString(rep.Table())
	if failures := rep.Failures(); len(failures) > 0 {
		return errors.New("a scenario failed a correctness check:\n  " + strings.Join(failures, "\n  "))
	}
	return ctx.Err()
}

func executeLoad(ctx context.Context, o loadOptions, scale loadScale, chosen []scenario) ([]ScenarioResult, error) {
	ip, ipErr := localIPv4()
	authority, err := writeAuthority(filepath.Join(o.Work, "receiver"), ip)
	if err != nil {
		return nil, err
	}
	srv := &localServer{
		Binary: o.Server, DatabaseURL: o.DatabaseURL, Work: filepath.Join(o.Work, "server"), Port: o.Port,
		Extra: map[string]string{
			"DHOW_SSE_MAX_STREAMS":   strconv.Itoa(scale.SSEMaxStreams),
			"DHOW_JOB_LOG_MAX_BYTES": strconv.Itoa(scale.LogMaxBytes),
			"SSL_CERT_FILE":          authority.CAFile,
		},
	}
	if ipErr == nil {
		srv.Extra["DHOW_NOTIFY_ALLOW_PRIVATE_CIDRS"] = ip.String() + "/32"
	}
	if err := resetDatabase(ctx, o.DatabaseURL); err != nil {
		return nil, err
	}
	if err := srv.Start(ctx); err != nil {
		return nil, err
	}
	defer srv.Stop()
	hc := &http.Client{Timeout: loadClientTimout, Transport: &http.Transport{MaxIdleConnsPerHost: loadClientConns, MaxConnsPerHost: 0}}
	w := &loadWorld{Srv: srv, HC: hc, Scale: scale, Opts: o, sessions: map[int]*Session{}, Authority: authority}
	w.API = &API{Base: srv.BaseURL(), HC: hc}
	members, admins := memberPlan(chosen, scale)
	if err := w.prepare(ctx, members, admins); err != nil {
		return nil, fmt.Errorf("prepare: %w; %s", err, srv.LogTail())
	}
	var out []ScenarioResult
	for _, s := range chosen {
		if err := srv.Alive(); err != nil {
			out = append(out, ScenarioResult{Name: s.Name, Scale: o.Scale, Problem: err.Error(), Skipped: true})
			continue
		}
		fmt.Fprintf(os.Stderr, "load: running %s\n", s.Name)
		out = append(out, w.measure(ctx, s.Name, func(c context.Context, r *ScenarioResult) { s.Run(c, w, r) }))
	}
	return out, nil
}
