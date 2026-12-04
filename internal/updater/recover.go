package updater

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	CodeManualRollback   = "MANUAL_ROLLBACK"
	ReasonManualRollback = "manual-rollback"
	RollbackTimeout      = 20 * time.Minute
	databaseLostNote     = "the database went back to the backup taken before the update, so anything written after the swap is gone"
)

var attentionCommands = []string{"dhow-server update recover", "dhow-server update status", "journalctl -u dhow-update"}

type RecoverOptions struct {
	Start  bool
	Manual bool
}

func (e *Engine) Recover(ctx context.Context, opts RecoverOptions) error {
	if err := e.verify(); err != nil {
		return err
	}
	e.beat()
	unlock, err := e.locker.Lock(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err := unlock(); err != nil {
			e.cfg.Log.Warn("release the update lock", "error", err)
		}
	}()
	return e.recoverPending(ctx, opts)
}

func (e *Engine) recoverPending(ctx context.Context, opts RecoverOptions) error {
	j, found, err := e.store.ReadJournal()
	if err != nil {
		return failWith(CodeInternal, fmt.Errorf("read the journal: %w", err))
	}
	if !found {
		return nil
	}
	switch j.Step {
	case StepPrepared:
		return e.close(ctx, j, fail(CodeInterrupted, "the update was cut short before anything changed"), false, opts.Start)
	case StepSwap, StepRollback:
		return e.undo(ctx, j, opts.Start)
	case StepCommitted:
		return e.finishCommitted(j)
	case StepAttention:
		if !opts.Manual {
			return ErrNeedsAttention
		}
		return e.undo(ctx, j, opts.Start)
	}
	return e.attention(ctx, j, fmt.Errorf("the journal has the unknown step %q", j.Step))
}

func (e *Engine) rollbackAfter(ctx context.Context, j Journal, cause error) error {
	j.Step, j.FailureCode = StepRollback, CodeOf(cause)
	return errors.Join(cause, e.undo(ctx, j, true))
}

func (e *Engine) undo(ctx context.Context, j Journal, start bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), RollbackTimeout)
	defer cancel()
	var journalErr error
	if j.Step != StepRollback {
		j.Step = StepRollback
		if j.FailureCode == "" {
			j.FailureCode = CodeInterrupted
		}
		journalErr = e.store.WriteJournal(j)
	}
	databaseRestored, err := e.restore(ctx, j, start)
	if err != nil {
		return errors.Join(journalErr, e.attention(ctx, j, err))
	}
	if start {
		if err := e.service.Restart(ctx); err != nil {
			return errors.Join(journalErr, e.attention(ctx, j, fmt.Errorf("start the previous version: %w", err)))
		}
		if err := e.waitHealthy(ctx, j.FromSha256); err != nil {
			return errors.Join(journalErr, e.attention(ctx, j, err))
		}
	}
	return errors.Join(journalErr, e.finishRolledBack(j, databaseRestored))
}

func (e *Engine) restore(ctx context.Context, j Journal, stopFirst bool) (bool, error) {
	current, err := e.files.Hash(e.cfg.InstalledBinary)
	if err != nil {
		return false, fmt.Errorf("hash the installed binary: %w", err)
	}
	databaseRestored := false
	if j.RestoreDatabase && current == j.ToSha256 {
		if stopFirst {
			if err := e.service.Stop(ctx); err != nil {
				return false, fmt.Errorf("stop dhow: %w", err)
			}
		}
		if err := e.tools.BackupRestore(ctx, j.BinaryPrevious, j.Backup); err != nil {
			return false, fmt.Errorf("restore the database: %w", err)
		}
		databaseRestored = true
	}
	if current == j.FromSha256 {
		return databaseRestored, nil
	}
	if saved, err := e.files.Hash(j.BinaryPrevious); err != nil || saved != j.FromSha256 {
		return databaseRestored, errors.Join(errors.New("the saved copy of the previous binary is missing or changed"), err)
	}
	if err := e.files.Install(j.BinaryPrevious, e.cfg.InstalledBinary); err != nil {
		return databaseRestored, fmt.Errorf("put the previous binary back: %w", err)
	}
	if after, err := e.files.Hash(e.cfg.InstalledBinary); err != nil || after != j.FromSha256 {
		return databaseRestored, errors.Join(errors.New("the installed binary is not the previous one after the restore"), err)
	}
	return databaseRestored, nil
}

func (e *Engine) finishRolledBack(j Journal, databaseRestored bool) error {
	manual := j.Reason == ReasonManualRollback
	message := fmt.Sprintf("%s was rolled back to %s; %s", j.To, j.From, messageFor(j.FailureCode))
	if databaseRestored {
		message += "; " + databaseLostNote
	}
	st := j.status(ResultRolledBack, j.FailureCode, message)
	st.DatabaseRestored, st.FinishedAt = databaseRestored, e.cfg.Now()
	steps := []func() error{func() error { return e.store.WriteStatus(st) }}
	if !manual {
		steps = append([]func() error{func() error { return e.store.AddFailed(j.To) }}, steps...)
		steps = append(steps, func() error { return e.store.ConsumeRequest(j.RequestId) })
	}
	steps = append(steps, e.files.ClearStage, e.store.RemoveJournal)
	for _, step := range steps {
		if err := step(); err != nil {
			return failWith(CodeInternal, err)
		}
	}
	return nil
}

func (e *Engine) attention(ctx context.Context, j Journal, cause error) error {
	stopErr := e.service.Stop(context.WithoutCancel(ctx))
	j.Step, j.FailureCode = StepAttention, CodeNeedsAttention
	e.cfg.Log.Error("the rollback failed", "error", cause)
	st := j.status(ResultNeedsAttention, CodeNeedsAttention, messageFor(CodeNeedsAttention))
	st.Commands, st.FinishedAt = attentionCommands, e.cfg.Now()
	return errors.Join(fmt.Errorf("%w: %w", ErrNeedsAttention, cause), stopErr, e.store.WriteJournal(j), e.store.WriteStatus(st))
}

func (e *Engine) Rollback(ctx context.Context, confirm string) error {
	if err := e.verify(); err != nil {
		return err
	}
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
	last, found, err := e.store.ReadLast()
	if err != nil {
		return failWith(CodeInternal, err)
	}
	if !found {
		return fail(CodeRollbackNotAllowed, "there is no finished update to go back from")
	}
	return e.rollbackTo(ctx, last.From, confirm)
}

func (e *Engine) rollbackTo(ctx context.Context, version, confirm string) error {
	j, err := e.rollbackPlan(version, confirm)
	if err != nil {
		return err
	}
	if err := e.store.WriteJournal(j); err != nil {
		return failWith(CodeInternal, err)
	}
	return e.undo(ctx, j, true)
}

func (e *Engine) rollbackPlan(version, confirm string) (Journal, error) {
	last, found, err := e.store.ReadLast()
	if err != nil {
		return Journal{}, failWith(CodeInternal, err)
	}
	now := e.cfg.Now()
	if !found || last.From != version || last.To != e.cfg.Installed {
		return Journal{}, fail(CodeRollbackNotAllowed, "only the version before the last update can be restored, and only while that update is installed")
	}
	if now.After(last.FinishedAt.Add(e.cfg.PreviousRetention)) {
		return Journal{}, fail(CodeRollbackNotAllowed, "the previous version is kept for %s and that time has passed", e.cfg.PreviousRetention.Round(time.Hour))
	}
	if installed, err := e.files.Hash(e.cfg.InstalledBinary); err != nil || installed != last.ToSha256 {
		return Journal{}, fail(CodeRollbackNotAllowed, "the installed binary is not the one the last update put there")
	}
	if saved, err := e.files.Hash(last.BinaryPrevious); err != nil || saved != last.FromSha256 {
		return Journal{}, fail(CodeRollbackNotAllowed, "the saved copy of the previous binary is gone or changed")
	}
	if last.RestoreDatabase {
		if confirm != last.From {
			return Journal{}, fail(CodeConfirmRequired, "the database goes back to the time of the update and later data is lost; confirm with the version %s", last.From)
		}
		if _, err := e.files.Hash(last.Backup); err != nil {
			return Journal{}, fail(CodeRollbackNotAllowed, "the backup taken before the update is gone")
		}
	}
	last.Step, last.FailureCode, last.StartedAt, last.FinishedAt = StepRollback, CodeManualRollback, now, time.Time{}
	last.Reason = ReasonManualRollback
	return last, nil
}
