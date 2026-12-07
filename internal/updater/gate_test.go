package updater

import (
	"context"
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

type fakeLock struct {
	err error
}

func (f fakeLock) Lock(context.Context) (func() error, error) {
	return func() error { return nil }, f.err
}

func TestTheGateRefusesAnyOpenJournalNobodyIsRunning(t *testing.T) {
	free, held := fakeLock{}, fakeLock{err: ErrBusy}
	for name, tc := range map[string]struct {
		in      fakeJournal
		lock    fakeLock
		blocked bool
		failed  bool
	}{
		"no journal":                       {in: fakeJournal{}, lock: free},
		"missing state folder":             {in: fakeJournal{err: fs.ErrNotExist}, lock: free},
		"swap with a helper running":       {in: fakeJournal{j: Journal{Step: StepSwap}, open: true}, lock: held},
		"swap that nobody finishes":        {in: fakeJournal{j: Journal{Step: StepSwap}, open: true}, lock: free, blocked: true},
		"rollback that nobody finishes":    {in: fakeJournal{j: Journal{Step: StepRollback}, open: true}, lock: free, blocked: true},
		"prepared that nobody finishes":    {in: fakeJournal{j: Journal{Step: StepPrepared}, open: true}, lock: free, blocked: true},
		"committed that nobody finishes":   {in: fakeJournal{j: Journal{Step: StepCommitted}, open: true}, lock: free, blocked: true},
		"needs the operator":               {in: fakeJournal{j: Journal{Step: StepAttention}, open: true}, lock: free, blocked: true},
		"needs the operator while running": {in: fakeJournal{j: Journal{Step: StepAttention}, open: true}, lock: held, blocked: true},
		"done step":                        {in: fakeJournal{j: Journal{Step: StepDone}, open: true}, lock: free},
		"unreadable journal":               {in: fakeJournal{err: errors.New("bad schema")}, lock: free, failed: true},
		"lock that cannot be checked":      {in: fakeJournal{j: Journal{Step: StepSwap}, open: true}, lock: fakeLock{err: errors.New("no lock folder")}, failed: true},
		"closed attention step":            {in: fakeJournal{j: Journal{Step: StepAttention}}, lock: free},
	} {
		err := Gate(t.Context(), tc.in, tc.lock)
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
	if err := Gate(t.Context(), s, fakeLock{}); !errors.As(err, &gate) {
		t.Fatalf("the gate did not stop on the journal of the VM test: %v", err)
	}
	if err := os.Remove(filepath.Join(s.StateDir, journalName)); err != nil {
		t.Fatal(err)
	}
	if err := Gate(t.Context(), s, fakeLock{}); err != nil {
		t.Fatalf("the gate stopped with no journal: %v", err)
	}
}

func TestTheGateSeesTheRealLockOfARunningHelper(t *testing.T) {
	locker := FileLocker{Path: filepath.Join(t.TempDir(), "lock")}
	swap := fakeJournal{j: Journal{Step: StepSwap}, open: true}
	unlock, err := locker.Lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := Gate(t.Context(), swap, locker); err != nil {
		t.Fatalf("the gate stopped dhow while the helper restarts it: %v", err)
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	var gate GateError
	if err := Gate(t.Context(), swap, locker); !errors.As(err, &gate) {
		t.Fatalf("the gate let dhow start on a swap nobody finishes: %v", err)
	}
}
