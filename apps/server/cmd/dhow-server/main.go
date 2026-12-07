package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
	"github.com/Khaymah/dhow/internal/buildinfo"
	"github.com/Khaymah/dhow/internal/updater"
)

const (
	commandHealthcheck = "healthcheck"
	commandVersion     = "version"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dhow-server:", err)
		printFix(os.Stderr, err, config.LocaleFromEnv())
		os.Exit(exitCode(err))
	}
}

func exitCode(err error) int {
	var backupFailure *backupError
	if errors.As(err, &backupFailure) {
		return backupFailure.ExitCode()
	}
	var incompatible *migrations.IncompatibleError
	if errors.As(err, &incompatible) {
		return incompatible.ExitCode()
	}
	var keyring *keys.Error
	if errors.As(err, &keyring) {
		return keyring.ExitCode()
	}
	var gate updater.GateError
	if errors.As(err, &gate) {
		return gate.ExitCode()
	}
	return 1
}

func run(ctx context.Context, args []string) error {
	switch {
	case len(args) == 0:
		return app.Run(ctx)
	case len(args) == 1 && args[0] == commandHealthcheck:
		return app.RunHealthcheck(ctx)
	case len(args) == 1 && args[0] == commandVersion:
		return printVersion(os.Stdout)
	case args[0] == app.CommandMigrate:
		return runMigrate(ctx, args[1:])
	case args[0] == app.CommandKeys:
		return runKeys(ctx, args[1:])
	case args[0] == commandBackup:
		return runBackupSignals(ctx, args[1:])
	case args[0] == app.CommandUpdate:
		return runUpdate(ctx, args[1:])
	case installer.IsCommand(args[0]):
		return runInstaller(ctx, args)
	default:
		return fmt.Errorf("unknown command %q; run without arguments to start the server, or use %q, %q, %q, %q, %q, %q, %q, %q or %q",
			args[0], commandHealthcheck, commandVersion, app.CommandMigrate, app.CommandKeys, commandBackup, app.CommandUpdate, installer.CommandInstall, installer.CommandDoctor, installer.CommandUninstall)
	}
}

func runMigrate(ctx context.Context, args []string) error {
	ctx, stop := signal.NotifyContext(ctx, stopSignals()...)
	defer stop()
	opts, handled, err := parseAgainstBackup(args)
	if handled {
		if err != nil {
			return err
		}
		return runMigrateAgainstBackup(ctx, opts)
	}
	return app.RunMigrate(ctx, args, os.Stdout)
}

func runKeys(ctx context.Context, args []string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.RunKeys(ctx, args, os.Stdout)
}

func runBackupSignals(ctx context.Context, args []string) error {
	ctx, stop := signal.NotifyContext(ctx, stopSignals()...)
	defer stop()
	return runBackup(ctx, args)
}

func runInstaller(ctx context.Context, args []string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return installer.Main(ctx, args, installer.App{
		Sys:         installer.NewHost(),
		DB:          installer.PostgresChecker{},
		In:          os.Stdin,
		InFD:        installer.StdinFD(os.Stdin),
		Out:         os.Stdout,
		Locale:      config.LocaleFromEnv(),
		UpdateCheck: config.UpdateCheckFromEnv(),
		Version:     buildinfo.Get().Version,
	}, os.Stderr)
}

func printVersion(w io.Writer) error {
	info := buildinfo.Get()
	if _, err := fmt.Fprintf(w, "dhow-server %s (%s, %s)\n", info.Version, info.Commit, info.GoVersion); err != nil {
		return err
	}
	if image := buildinfo.DeploySSHImage(); image != "" {
		_, err := fmt.Fprintf(w, "deploy plugin image %s\n", image)
		return err
	}
	return nil
}
