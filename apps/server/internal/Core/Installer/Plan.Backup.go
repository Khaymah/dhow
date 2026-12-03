package installer

import (
	"bytes"
	"context"
	"errors"

	engine "github.com/Khaymah/dhow/internal/installer"
)

const backupTimerName = BackupServiceName + ".timer"

func (b *Builder) backupSteps() []Step {
	if !b.A.DailyBackup {
		return backupTimerOffSteps(b.Sys, b.M)
	}
	files := []fileSpec{
		{Path: BackupUnitPath, Data: BackupUnitFile, Mode: modeRootPublic},
		{Path: BackupTimerPath, Data: BackupTimerFile, Mode: modeRootPublic},
	}
	units := b.ConfigStep(b.M.T(KeyStepBackupUnits), files, []Command{Cmd("systemctl", "daemon-reload")},
		func(context.Context) (bool, error) { return b.filesMatch(files) })
	undoUnits := units.Undo
	units.Undo = func(ctx context.Context) error {
		err := undoUnits(ctx)
		_, rerr := b.Sys.Run(ctx, Cmd("systemctl", "daemon-reload"))
		return errors.Join(err, rerr)
	}
	enable := Cmd("systemctl", "enable", "--now", backupTimerName)
	disable := Cmd("systemctl", "disable", "--now", backupTimerName)
	timer := Step{
		Title:    b.M.T(KeyStepBackupTimer),
		Commands: []string{enable.String()},
		Done: func(ctx context.Context) (bool, error) {
			return succeeds(ctx, b.Sys, Cmd("systemctl", "is-enabled", "--quiet", backupTimerName)) &&
				succeeds(ctx, b.Sys, Cmd("systemctl", "is-active", "--quiet", backupTimerName)), nil
		},
		Apply: func(ctx context.Context) error {
			_, err := run(ctx, b.Sys, enable)
			return err
		},
		Undo: func(ctx context.Context) error {
			_, err := run(ctx, b.Sys, disable)
			return err
		},
	}
	return []Step{units, timer}
}

func foreignBackupUnit(sys System) string {
	for _, f := range []struct {
		path string
		data []byte
	}{{BackupUnitPath, BackupUnitFile}, {BackupTimerPath, BackupTimerFile}} {
		if !exists(sys, f.path) {
			continue
		}
		have, err := sys.ReadFile(f.path)
		if err != nil || !bytes.Equal(have, f.data) {
			return f.path
		}
	}
	return ""
}

func backupTimerOffSteps(sys System, m Messages) []Step {
	if !exists(sys, BackupTimerPath) && !exists(sys, BackupUnitPath) {
		return nil
	}
	if foreignBackupUnit(sys) != "" {
		return nil
	}
	disable := Cmd("systemctl", "disable", "--now", backupTimerName)
	reload := Cmd("systemctl", "daemon-reload")
	step := engine.RemoveStep(sys, m.T(KeyStepBackupTimerOff), BackupTimerPath, BackupUnitPath)
	remove := step.Apply
	step.Commands = []string{disable.String(), reload.String()}
	step.Apply = func(ctx context.Context) error {
		if err := errors.Join(runIf(ctx, sys, exists(sys, BackupTimerPath), disable), remove(ctx)); err != nil {
			return err
		}
		_, err := run(ctx, sys, reload)
		return err
	}
	return []Step{step}
}

func runIf(ctx context.Context, sys System, condition bool, c Command) error {
	if !condition {
		return nil
	}
	_, err := run(ctx, sys, c)
	return err
}
