package updater

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	DefaultHealthDeadline    = 120 * time.Second
	DefaultStableWindow      = 60 * time.Second
	DefaultPollInterval      = 2 * time.Second
	DefaultPreviousRetention = 7 * 24 * time.Hour
	DefaultBackupKeep        = 3
	DefaultSpaceMargin       = 512 << 20
	RequiredPostgresMajor    = 18
	databaseGrowthPercent    = 130
	percent                  = 100
	maxMessageBytes          = 512
)

type Config struct {
	Installed         string
	InstalledBinary   string
	Arch              string
	PostgresMajor     int
	HealthDeadline    time.Duration
	StableWindow      time.Duration
	PollInterval      time.Duration
	PreviousRetention time.Duration
	BackupKeep        int
	SpaceMargin       uint64
	Now               func() time.Time
	Sleep             func(ctx context.Context, d time.Duration) error
	Log               *slog.Logger
}

type Deps struct {
	Locker   Locker
	Source   Source
	Store    Store
	Files    Files
	Tools    Tools
	Service  Service
	Probe    Probe
	Quiescer Quiescer
}

type Engine struct {
	cfg      Config
	locker   Locker
	source   Source
	store    Store
	files    Files
	tools    Tools
	service  Service
	probe    Probe
	quiescer Quiescer
}

func New(cfg Config, d Deps) (*Engine, error) {
	if _, err := updatefeed.CompareVersions(cfg.Installed, cfg.Installed); err != nil {
		return nil, fmt.Errorf("the installed version %q is not a release version: %w", cfg.Installed, err)
	}
	if cfg.InstalledBinary == "" || cfg.Arch == "" {
		return nil, errors.New("the updater needs the installed binary path and the architecture")
	}
	if d.Locker == nil || d.Source == nil || d.Store == nil || d.Files == nil || d.Tools == nil || d.Service == nil || d.Probe == nil || d.Quiescer == nil {
		return nil, errors.New("the updater needs every dependency")
	}
	return &Engine{
		cfg: cfg.withDefaults(), locker: d.Locker, source: d.Source, store: d.Store, files: d.Files,
		tools: d.Tools, service: d.Service, probe: d.Probe, quiescer: d.Quiescer,
	}, nil
}

func (c Config) withDefaults() Config {
	c.PostgresMajor = cmpOr(c.PostgresMajor, RequiredPostgresMajor)
	c.HealthDeadline = cmpOr(c.HealthDeadline, DefaultHealthDeadline)
	c.StableWindow = cmpOr(c.StableWindow, DefaultStableWindow)
	c.PollInterval = cmpOr(c.PollInterval, DefaultPollInterval)
	c.PreviousRetention = cmpOr(c.PreviousRetention, DefaultPreviousRetention)
	c.BackupKeep = cmpOr(c.BackupKeep, DefaultBackupKeep)
	c.SpaceMargin = cmpOr(c.SpaceMargin, DefaultSpaceMargin)
	if c.Now == nil {
		c.Now = func() time.Time { return time.Now().UTC() }
	}
	if c.Sleep == nil {
		c.Sleep = sleepContext
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	return c
}

func cmpOr[T comparable](value, fallback T) T {
	var zero T
	if value == zero {
		return fallback
	}
	return value
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (e *Engine) Apply(ctx context.Context) error {
	unlock, err := e.locker.Lock(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err := unlock(); err != nil {
			e.cfg.Log.Warn("release the update lock", "error", err)
		}
	}()
	if err := e.recoverPending(ctx, RecoverOptions{Start: true}); err != nil {
		return err
	}
	req, found, err := e.store.ReadRequest()
	if err != nil {
		return e.refuse(Request{}, failWith(CodeRequestInvalid, err))
	}
	if !found {
		return nil
	}
	if err := req.window(e.cfg.Now()); err != nil {
		if CodeOf(err) == CodeWindowClosed {
			return e.refuse(req, err)
		}
		return err
	}
	if req.Reason == ReasonRollback {
		return e.rollbackTo(ctx, req, "", true)
	}
	return e.upgrade(ctx, req)
}

func (e *Engine) refuse(req Request, cause error) error {
	st := Status{
		Schema: StatusSchema, RequestId: req.RequestId, Step: "refused", Result: ResultFailed, Code: CodeOf(cause),
		Message: shorten(cause.Error()), From: e.cfg.Installed, To: req.Version, Commands: []string{},
		StartedAt: e.cfg.Now(), FinishedAt: e.cfg.Now(),
	}
	return errors.Join(cause, e.store.WriteStatus(st), e.store.ConsumeRequest())
}

func shorten(text string) string {
	if len(text) <= maxMessageBytes {
		return text
	}
	return text[:maxMessageBytes]
}

func (e *Engine) upgrade(ctx context.Context, req Request) error {
	newer, err := versionNewer(req.Version, e.cfg.Installed)
	switch {
	case err != nil:
		return e.refuse(req, failWith(CodeRequestInvalid, err))
	case !newer:
		return e.refuse(req, fail(CodeNotNewer, "%s is not newer than the installed %s", req.Version, e.cfg.Installed))
	}
	failed, err := e.store.ReadFailed()
	if err != nil {
		return e.refuse(req, failWith(CodeInternal, err))
	}
	if req.Reason == ReasonPolicy && slices.Contains(failed, req.Version) {
		return e.refuse(req, fail(CodeFailedBefore, "%s failed on this machine before, so it is not tried again by policy", req.Version))
	}
	j := Journal{
		Schema: JournalSchema, RequestId: req.RequestId, Reason: req.Reason, Step: StepPrepared,
		From: e.cfg.Installed, To: req.Version, StartedAt: e.cfg.Now(),
	}
	if err := e.store.WriteJournal(j); err != nil {
		return failWith(CodeInternal, err)
	}
	if err := e.prepare(ctx, &j); err != nil {
		if errors.Is(err, updatefeed.ErrUnreachable) {
			return e.postpone(j, err)
		}
		return e.abort(j, err)
	}
	if err := e.quiescer.Quiesce(ctx); err != nil {
		return e.postpone(j, fail(CodeInternal, "dhow could not be made quiet, so the update waits for the next window: %w", err))
	}
	return e.swapAndVerify(ctx, &j)
}

func (e *Engine) prepare(ctx context.Context, j *Journal) error {
	e.progress(*j, "verify")
	rel, err := e.source.Release(ctx, j.To)
	if err != nil {
		return err
	}
	if rel.Version != j.To {
		return fail(CodeNotInFeed, "the feed answered with %s instead of %s", rel.Version, j.To)
	}
	artifact, err := selectArtifact(rel, e.cfg.Arch)
	if err != nil {
		return err
	}
	e.progress(*j, "stage")
	data, err := e.source.Archive(ctx, rel, artifact)
	if err != nil {
		return err
	}
	binary, err := extractBinary(data)
	if err != nil {
		return err
	}
	if j.Staged, err = e.files.Stage(ServerBinaryName, binary); err != nil {
		return failWith(CodeInternal, err)
	}
	j.ToSha256, j.RestoreDatabase = hashBytes(binary), rel.Contract
	if err := e.preflight(ctx, rel, artifact); err != nil {
		return err
	}
	e.progress(*j, "backup")
	if j.Backup, err = e.tools.BackupCreate(ctx, e.cfg.InstalledBinary, e.cfg.BackupKeep); err != nil {
		return fail(CodeBackupFailed, "%w", err)
	}
	if err := e.tools.DryRun(ctx, j.Staged, j.Backup); err != nil {
		return fail(CodePreflightMigrate, "%w", err)
	}
	return e.store.WriteJournal(*j)
}

func (e *Engine) preflight(ctx context.Context, rel updatefeed.Release, artifact updatefeed.Artifact) error {
	if rel.RequiresFrom != "" {
		c, err := updatefeed.CompareVersions(e.cfg.Installed, rel.RequiresFrom)
		if err != nil || c < 0 {
			return fail(CodePreflightFloor, "%s can only be installed from %s or newer; update to a release in between first", rel.Version, rel.RequiresFrom)
		}
	}
	if rel.SchemaFloor != "" {
		if c, err := updatefeed.CompareVersions(rel.SchemaFloor, rel.Version); err != nil || c > 0 {
			return fail(CodePreflightFloor, "the schema floor %s is above the release %s", rel.SchemaFloor, rel.Version)
		}
	}
	db, err := e.tools.Database(ctx)
	if err != nil {
		return fail(CodePreflightPostgres, "read the database: %w", err)
	}
	dump, err := e.tools.DumpMajor(ctx)
	if err != nil {
		return fail(CodePreflightPostgres, "read the pg_dump version: %w", err)
	}
	if db.Major != e.cfg.PostgresMajor || dump != db.Major {
		return fail(CodePreflightPostgres, "PostgreSQL %d with pg_dump %d; the update needs both on %d", db.Major, dump, e.cfg.PostgresMajor)
	}
	free, err := e.files.FreeBytes()
	if err != nil {
		return fail(CodePreflightSpace, "read the free space: %w", err)
	}
	need := uint64(max(db.Bytes, 0))*databaseGrowthPercent/percent + uint64(max(artifact.Size, 0)) + e.cfg.SpaceMargin
	if free < need {
		return fail(CodePreflightSpace, "%d bytes are free and the update needs %d", free, need)
	}
	return nil
}

func (e *Engine) progress(j Journal, label string) {
	j.Step = label
	if err := e.store.WriteStatus(j.status(ResultRunning, "", "")); err != nil {
		e.cfg.Log.Warn("write the update status", "step", label, "error", err)
	}
}

func (e *Engine) abort(j Journal, cause error) error {
	return errors.Join(cause, e.close(j, cause, true))
}

func (e *Engine) postpone(j Journal, cause error) error {
	return errors.Join(cause, e.close(j, cause, false))
}

func (e *Engine) close(j Journal, cause error, consume bool) error {
	st := j.status(ResultFailed, CodeOf(cause), shorten(cause.Error()))
	st.FinishedAt = e.cfg.Now()
	steps := []func() error{func() error { return e.store.WriteStatus(st) }}
	if consume {
		steps = append(steps, e.store.ConsumeRequest)
	}
	steps = append(steps, e.files.ClearStage, e.store.RemoveJournal)
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) swapAndVerify(ctx context.Context, j *Journal) error {
	var err error
	if j.FromSha256, err = e.files.Hash(e.cfg.InstalledBinary); err != nil {
		return e.abort(*j, fail(CodeSwapFailed, "hash the installed binary: %w", err))
	}
	if j.BinaryPrevious, err = e.files.SavePrevious(e.cfg.InstalledBinary, e.cfg.Installed); err != nil {
		return e.abort(*j, fail(CodeSwapFailed, "save the current binary: %w", err))
	}
	if saved, err := e.files.Hash(j.BinaryPrevious); err != nil || saved != j.FromSha256 {
		return e.abort(*j, fail(CodeSwapFailed, "the saved copy of the current binary does not match it"))
	}
	e.progress(*j, "swap")
	j.Step = StepSwap
	if err := e.store.WriteJournal(*j); err != nil {
		return e.abort(*j, failWith(CodeSwapFailed, err))
	}
	if err := e.files.Install(j.Staged, e.cfg.InstalledBinary); err != nil {
		return e.rollbackAfter(ctx, *j, fail(CodeSwapFailed, "install the new binary: %w", err))
	}
	if err := e.service.Restart(ctx); err != nil {
		return e.rollbackAfter(ctx, *j, fail(CodeSwapFailed, "restart dhow: %w", err))
	}
	e.progress(*j, "health")
	if err := e.waitHealthy(ctx, j.ToSha256); err != nil {
		return e.rollbackAfter(ctx, *j, err)
	}
	j.Step, j.FinishedAt = StepCommitted, e.cfg.Now()
	if err := e.store.WriteJournal(*j); err != nil {
		return e.rollbackAfter(ctx, *j, failWith(CodeInternal, err))
	}
	return e.finishCommitted(*j)
}

func (e *Engine) finishCommitted(j Journal) error {
	st := j.status(ResultOK, "", "")
	st.Step, st.FinishedAt = StepDone, j.FinishedAt
	done := j
	done.Step = StepDone
	steps := []func() error{
		func() error { return e.store.WriteStatus(st) },
		func() error { return e.store.WriteLast(done) },
		func() error {
			return e.files.PrunePrevious(j.FinishedAt.Add(-e.cfg.PreviousRetention), j.BinaryPrevious)
		},
		e.files.ClearStage,
		e.store.ConsumeRequest,
		e.store.RemoveJournal,
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return failWith(CodeInternal, err)
		}
	}
	return nil
}
