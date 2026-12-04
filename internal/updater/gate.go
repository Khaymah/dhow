package updater

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
)

const ExitGate = 78

type GateError struct{}

func (GateError) Error() string {
	return "an update did not finish and nobody is running it: dhow stays stopped until `dhow-server update recover --manual` finishes"
}

func (GateError) ExitCode() int { return ExitGate }

type JournalReader interface {
	ReadJournal() (Journal, bool, error)
}

func Gate(ctx context.Context, store JournalReader, locker Locker) error {
	j, open, err := store.ReadJournal()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the update journal: %w", err)
	}
	if !open || j.Step == StepDone {
		return nil
	}
	if j.Step == StepAttention {
		return GateError{}
	}
	unlock, err := locker.Lock(ctx)
	if errors.Is(err, ErrBusy) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check for a running update helper: %w", err)
	}
	if err := unlock(); err != nil {
		return fmt.Errorf("release the update lock: %w", err)
	}
	return GateError{}
}
