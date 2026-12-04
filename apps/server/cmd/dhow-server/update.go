package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"runtime"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	"github.com/Khaymah/dhow/internal/buildinfo"
	"github.com/Khaymah/dhow/internal/updatefeed"
	"github.com/Khaymah/dhow/internal/updater"
)

const updatePgDump = "pg_dump"

var errUpdateNeedsRoot = errors.New("this update command changes the installed binary and the service, so it runs as root")

func runUpdate(ctx context.Context, args []string) error {
	opts, err := app.ParseUpdateArgs(args)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, stopSignals()...)
	defer stop()
	if opts.Command == app.UpdateStatus {
		return printUpdateStatus(os.Stdout, newUpdateStore(0))
	}
	if opts.Command == app.UpdateGate {
		return updater.Gate(ctx, newUpdateStore(0), updater.FileLocker{Path: updater.PathLock})
	}
	if os.Geteuid() != updater.RootUID {
		return errUpdateNeedsRoot
	}
	engine, err := newUpdateEngine()
	if err != nil {
		return err
	}
	switch opts.Command {
	case app.UpdateApply:
		noteHost(ctx)
		err = engine.Apply(ctx)
		noteHost(ctx)
	case app.UpdateRollback:
		err = engine.Rollback(ctx, opts.Confirm)
	default:
		err = engine.Recover(ctx, updater.RecoverOptions{Start: !opts.NoStart, Manual: opts.Manual})
	}
	if updater.IsDeferred(err) {
		_, werr := fmt.Fprintln(os.Stdout, err.Error())
		return werr
	}
	return err
}

func noteHost(ctx context.Context) {
	uid, _, err := serviceIDs()
	if err == nil {
		store := newUpdateStore(uid)
		err = store.Verify()
		if err == nil {
			var data []byte
			data, err = json.Marshal(installer.CollectHostFacts(context.WithoutCancel(ctx), installer.NewHost(), time.Now()))
			if err == nil {
				err = store.WriteHost(data)
			}
		}
	}
	if err != nil {
		slog.Warn("write the host checks", "error", err)
	}
}

func serviceIDs() (uid, gid uint32, err error) {
	owner, err := user.Lookup(updater.ServiceUser)
	if err != nil {
		return 0, 0, fmt.Errorf("find the service user: %w", err)
	}
	u, uidErr := strconv.ParseUint(owner.Uid, 10, 32)
	g, gidErr := strconv.ParseUint(owner.Gid, 10, 32)
	if err := errors.Join(uidErr, gidErr); err != nil {
		return 0, 0, fmt.Errorf("the service user has no numeric id: %w", err)
	}
	return uint32(u), uint32(g), nil
}

func newUpdateStore(requestUID uint32) updater.DiskStore {
	return updater.DiskStore{
		RequestDir: updater.PathRequestDir, StateDir: updater.PathStateDir, RequestUID: requestUID, OwnUID: updater.RootUID,
	}
}

func printUpdateStatus(out io.Writer, store updater.DiskStore) error {
	status, found, err := store.ReadStatus()
	if err != nil {
		return err
	}
	journal, open, err := store.ReadJournal()
	if err != nil {
		return err
	}
	doc := struct {
		Status      *updater.Status  `json:"Status"`
		OpenJournal *updater.Journal `json:"OpenJournal"`
	}{}
	if found {
		doc.Status = &status
	}
	if open {
		doc.OpenJournal = &journal
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

func newUpdateEngine() (*updater.Engine, error) {
	uid, gid, err := serviceIDs()
	if err != nil {
		return nil, err
	}
	migrate, err := config.LoadMigrate(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("invalid configuration:\n%w", err)
	}
	listen, err := config.LoadListenAddr(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}
	readyURL, err := app.ReadyURL(listen)
	if err != nil {
		return nil, err
	}
	dbConfig, err := pgx.ParseConfig(migrate.DatabaseURL)
	if err != nil {
		return nil, errors.New("the database address is not valid")
	}
	network, err := config.LoadUpdateNetwork(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}
	dev, _ := strconv.ParseBool(os.Getenv(config.EnvDev))
	client, err := newFeedClient(network, dev)
	if err != nil {
		return nil, err
	}
	keyFile := config.BackupKeyCredential(os.Getenv)
	adminFile := config.UpdateAdminURLCredential(os.Getenv)
	store := newUpdateStore(uid)
	store.MotdPath = updater.PathMotd
	runner := updater.ExecRunner{Stderr: os.Stderr}
	systemd := updater.Systemd{Runner: runner}
	return updater.New(updater.Config{
		Installed: buildinfo.Get().Version, InstalledBinary: updater.PathInstalledBinary, Arch: runtime.GOARCH,
	}, updater.Deps{
		Locker: updater.FileLocker{Path: updater.PathLock},
		Source: updater.FeedSource{Client: client.client, Targets: client.targets, Store: store},
		Store:  store,
		Files: updater.DiskFiles{
			StateDir: updater.PathStateDir, StageDir: updater.PathStage, PreviousDir: updater.PathPrevious, DryRunDir: updater.PathDryRun,
			BinaryPath: updater.PathInstalledBinary, OwnUID: updater.RootUID, DryRunUID: uid, DryRunGID: gid,
		},
		Tools: updater.CommandTools{
			Runner: runner, KeyFile: keyFile, DatabaseURL: migrate.DatabaseURL, DatabaseName: dbConfig.Database,
			BackupDir: updater.PathBackups, DumpCommand: updatePgDump, ServiceUser: updater.ServiceUser, AdminURLFile: adminFile, SecretDir: updater.PathStateDir,
		},
		Service:  systemd,
		Probe:    updater.SystemdProbe{Systemd: systemd, HTTPReady: updater.HTTPReady{URL: readyURL}},
		Quiescer: updater.StopQuiesce{Service: systemd},
	})
}

type feedClients struct {
	client  *updatefeed.Client
	targets updatefeed.Source
}

func newFeedClient(network config.Updates, dev bool) (feedClients, error) {
	metadata, targets, err := app.NewUpdateSources(network, dev)
	if err != nil {
		return feedClients{}, err
	}
	client, err := updatefeed.New(updatefeed.Options{Metadata: metadata, Targets: targets})
	if err != nil {
		return feedClients{}, err
	}
	return feedClients{client: client, targets: targets}, nil
}
