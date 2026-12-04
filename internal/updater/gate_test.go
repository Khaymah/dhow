package updater

import (
	"errors"
	"io/fs"
	"testing"
)

type fakeJournal struct {
	j    Journal
	open bool
	err  error
}

func (f fakeJournal) ReadJournal() (Journal, bool, error) { return f.j, f.open, f.err }

func TestTheGateRefusesOnlyWhileTheJournalNeedsAttention(t *testing.T) {
	for name, tc := range map[string]struct {
		in      fakeJournal
		blocked bool
		failed  bool
	}{
		"no journal":            {in: fakeJournal{}},
		"missing state folder":  {in: fakeJournal{err: fs.ErrNotExist}},
		"update in the swap":    {in: fakeJournal{j: Journal{Step: StepSwap}, open: true}},
		"needs the operator":    {in: fakeJournal{j: Journal{Step: StepAttention}, open: true}, blocked: true},
		"unreadable journal":    {in: fakeJournal{err: errors.New("bad schema")}, failed: true},
		"closed attention step": {in: fakeJournal{j: Journal{Step: StepAttention}}},
	} {
		err := Gate(tc.in)
		var gate GateError
		if got := errors.As(err, &gate); got != tc.blocked {
			t.Errorf("%s: blocked=%v, want %v (%v)", name, got, tc.blocked, err)
		}
		if tc.blocked && gate.ExitCode() != 78 {
			t.Errorf("%s: exit code %d, want 78", name, gate.ExitCode())
		}
		if (err != nil && !tc.blocked) != tc.failed {
			t.Errorf("%s: failure=%v, want %v", name, err != nil && !tc.blocked, tc.failed)
		}
	}
}
