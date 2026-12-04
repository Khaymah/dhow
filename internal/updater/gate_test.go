package updater

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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

const guestAttentionJournal = `{"Schema":1,"RequestId":"0198f0a2-0000-7000-8000-0000000000aa","Reason":"user","Step":"attention","From":"1.0.4","To":"1.0.5","FromSha256":"","ToSha256":"","Backup":"","BinaryPrevious":"","Staged":"","RestoreDatabase":false,"Quiesced":false,"FailureCode":"NEEDS_ATTENTION","StartedAt":"2026-12-04T10:00:00Z"}`

func TestTheGateReadsTheJournalTheVMTestWrites(t *testing.T) {
	s := diskStore(t)
	if err := os.WriteFile(filepath.Join(s.StateDir, journalName), []byte(guestAttentionJournal+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gate GateError
	if err := Gate(s); !errors.As(err, &gate) {
		t.Fatalf("the gate did not stop on the journal of the VM test: %v", err)
	}
	if err := os.Remove(filepath.Join(s.StateDir, journalName)); err != nil {
		t.Fatal(err)
	}
	if err := Gate(s); err != nil {
		t.Fatalf("the gate stopped with no journal: %v", err)
	}
}
