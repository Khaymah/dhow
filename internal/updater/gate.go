package updater

import (
	"errors"
	"fmt"
	"io/fs"
)

const ExitGate = 78

type GateError struct{}

func (GateError) Error() string {
	return "an update needs the operator: dhow stays stopped until `dhow-server update recover --manual` finishes"
}

func (GateError) ExitCode() int { return ExitGate }

type JournalReader interface {
	ReadJournal() (Journal, bool, error)
}

func Gate(store JournalReader) error {
	j, open, err := store.ReadJournal()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the update journal: %w", err)
	}
	if open && j.Step == StepAttention {
		return GateError{}
	}
	return nil
}
