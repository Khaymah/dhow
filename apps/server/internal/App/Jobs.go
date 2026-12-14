package app

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	runnerauth "github.com/Khaymah/dhow/apps/server/internal/Core/RunnerAuth"
	instancesettings "github.com/Khaymah/dhow/apps/server/internal/Core/Settings"
	streams "github.com/Khaymah/dhow/apps/server/internal/Core/Streams"
	jobs "github.com/Khaymah/dhow/apps/server/internal/Modules/Jobs"
)

func StartSettings(ctx context.Context, store *instancesettings.Store) func() {
	bgCtx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	background.Go(func() { store.Run(bgCtx) })
	return func() {
		cancel()
		background.Wait()
	}
}

func StartJobs(ctx context.Context, j *jobs.Service, log *slog.Logger) (func(), error) {
	if err := j.PrepareExports(); err != nil {
		return nil, fmt.Errorf("prepare the job log export directory before serving: %w", err)
	}
	parts, err := j.MaintainLogPartitions(ctx)
	if err != nil {
		return nil, fmt.Errorf("prepare job log partitions before serving: %w", err)
	}
	log.Info("job log partitions ready", "created", parts.Created, "dropped", parts.Dropped, "skipped", parts.Skipped)
	res, err := j.Reconcile(ctx)
	if err != nil {
		return nil, fmt.Errorf("reconcile jobs before serving: %w", err)
	}
	log.Info("jobs reconciled", "expired_leases", res.ExpiredLeases, "revoked_leases", res.RevokedLeases,
		"canceled_unstarted", res.CanceledUnstarted, "start_timeouts", res.StartTimeouts, "timed_out", res.TimedOut,
		"queue_timeouts", res.QueueTimeouts)
	bgCtx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	background.Go(func() { j.RunListener(bgCtx) })
	background.Go(func() { j.RunReconciler(bgCtx) })
	background.Go(func() { j.RunLogMaintenance(bgCtx) })
	background.Go(func() { j.RunExportRetention(bgCtx) })
	return func() {
		cancel()
		j.Drain()
		background.Wait()
		j.WaitExports()
	}, nil
}

func buildJobs(
	ctx context.Context, in Infra, keys *runnerauth.Keys, bus *eventbus.Bus, store *instancesettings.Store, secrets jobs.SecretResolver,
	revocations *streams.Revocations,
) (*jobs.Service, *pgxpool.Pool, error) {
	logPool, err := logReadPool(ctx, in.Pool, in.Config.Logs)
	if err != nil {
		return nil, nil, err
	}
	opts := jobs.Options{
		DB: in.Pool, Keys: keys, Secrets: secrets, Bus: bus, Listen: listener(in.Pool),
		MaxPolls: in.Config.RunnerMaxPolls, Logs: in.Config.Logs, StreamWriteWait: in.LogStreamWriteWait,
		ReadWait: in.LogReadWait, Log: in.Log, ManualJobs: in.Config.Dev || in.ManualJobs,
		LogSettings: func() config.LogSettings { return store.Current().Values.Logs }, Revocations: revocations, ExportDir: exportDirOf(in),
		ExportFreeSpace: in.Export.FreeSpace, ExportTotalMax: in.Export.TotalMax,
	}
	if logPool != nil {
		opts.Reads = logPool
	}
	service := jobs.NewService(opts)
	jobs.Subscribe(bus, service)
	return service, logPool, nil
}

func logReadPool(ctx context.Context, pool *pgxpool.Pool, logs config.Logs) (*pgxpool.Pool, error) {
	if pool == nil {
		return nil, nil
	}
	conns := logs.ReadConns
	if conns <= 0 {
		conns = config.LogReadConnsDefault
	}
	cfg := pool.Config().Copy()
	cfg.MaxConns = int32(conns)
	cfg.MinConns = 0
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(config.LogReadStatementWait.Milliseconds(), 10)
	cfg.ConnConfig.RuntimeParams["application_name"] = config.DatabaseAppName + "-logs"
	logPool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open the job log read pool: %w", err)
	}
	return logPool, nil
}

func exportDirOf(in Infra) string {
	dir := in.Config.Artifacts.BlobDir
	if dir == "" {
		dir = config.DefaultArtifacts().BlobDir
	}
	return filepath.Join(dir, config.LogExportDirName)
}
