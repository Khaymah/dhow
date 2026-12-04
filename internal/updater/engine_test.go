package updater

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

func apply(t *testing.T, w *world) error {
	t.Helper()
	return w.engine(t, nil).Apply(context.Background())
}

func assertUntouched(t *testing.T, w *world) {
	t.Helper()
	if !bytes.Equal(w.installed, oldBinary) {
		t.Error("the installed binary changed")
	}
	if len(w.staged) != 0 || len(w.previous) != 0 || w.journal != nil || w.serviceOps != 0 || !w.running || w.runningSha != hashBytes(oldBinary) {
		t.Errorf("state changed: staged=%d previous=%d journal=%v restarts=%d running=%v", len(w.staged), len(w.previous), w.journal, w.serviceOps, w.running)
	}
}

func indexOf(t *testing.T, trace []string, name string) int {
	t.Helper()
	i := slices.Index(trace, name)
	if i < 0 {
		t.Fatalf("%s is missing from %v", name, trace)
	}
	return i
}

func TestApplyUpgradesAndRunsTheStepsInOrder(t *testing.T) {
	w := newWorld(t)
	if err := apply(t, w); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w.installed, newBinary) || w.runningSha != hashBytes(newBinary) || !w.running {
		t.Fatal("the new version is not installed and running")
	}
	if w.status == nil || w.status.Result != ResultOK || w.status.To != newVersion || w.last == nil || w.last.Step != StepDone {
		t.Fatalf("status %+v last %+v", w.status, w.last)
	}
	if w.journal != nil || w.request != nil || len(w.staged) != 0 {
		t.Fatal("the journal, the request and the stage are not cleaned")
	}
	if !bytes.Equal(w.previous["/previous/dhow-server-1.0.0"], oldBinary) || len(w.backups) != 2 {
		t.Fatal("the old binary or the backup is not kept")
	}
	order := []string{
		"Source.Release", "Source.Archive", "Files.Stage", "Tools.Database", "Tools.BackupCreate", "Tools.DryRun",
		"Files.SavePrevious", "Store.WriteJournal(swap)", "Files.Install", "Service.Restart", "Probe.Ready", "Store.WriteJournal(committed)", "Store.WriteLast",
	}
	last := -1
	for _, name := range order {
		i := indexOf(t, w.trace, name)
		if i <= last {
			t.Fatalf("%s ran out of order in %v", name, w.trace)
		}
		last = i
	}
}

func TestApplyRefusesWithoutChange(t *testing.T) {
	cases := []struct {
		name  string
		setup func(w *world)
		code  string
	}{
		{"an older version", func(w *world) { w.request.Version = "0.9.0" }, CodeNotNewer},
		{"the installed version again", func(w *world) { w.request.Version = oldVersion }, CodeNotNewer},
		{"a version the signed feed does not list", func(w *world) { w.feedErr = ErrNotInFeed }, CodeNotInFeed},
		{"a feed with a bad signature", func(w *world) { w.feedErr = updatefeed.ErrSignatureInvalid }, updatefeed.CodeSignatureInvalid},
		{"a feed that answers with another version", func(w *world) { w.release.Version = "1.2.0" }, CodeNotInFeed},
		{"no archive for this machine", func(w *world) { w.release.Artifacts[0].Arch = "arm64" }, CodeNoArtifact},
		{"a version that failed here before", func(w *world) { w.failed = []string{newVersion} }, CodeFailedBefore},
		{"a release that needs a newer installed version", func(w *world) { w.release.RequiresFrom = "1.0.5" }, CodePreflightFloor},
		{"a schema floor above the release", func(w *world) { w.release.SchemaFloor = "2.0.0" }, CodePreflightFloor},
		{"a migration that fails on the restored backup", func(w *world) { w.dryRunFails = true }, CodePreflightMigrate},
		{"a request after its window", func(w *world) { w.request.NotAfter = w.now.Add(-time.Minute) }, CodeWindowClosed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			tc.setup(w)
			err := apply(t, w)
			if got := CodeOf(err); got != tc.code {
				t.Fatalf("code %q, error %v", got, err)
			}
			assertUntouched(t, w)
			if w.request != nil || w.status == nil || w.status.Result != ResultFailed || w.status.Code != tc.code {
				t.Fatalf("request %v status %+v", w.request, w.status)
			}
		})
	}
}

func TestApplyWaitsInsteadOfRefusingWhenTheWindowIsNotOpenOrDhowIsBusy(t *testing.T) {
	w := newWorld(t)
	w.request.NotBefore = w.now.Add(time.Hour)
	if err := apply(t, w); CodeOf(err) != CodeWindowNotOpen {
		t.Fatalf("got %v", err)
	}
	if w.request == nil || w.status != nil {
		t.Fatal("a request that is not due yet must stay in place, with no status")
	}
	assertUntouched(t, w)

	w = newWorld(t)
	w.locked = true
	if err := apply(t, w); !errors.Is(err, ErrBusy) || CodeOf(err) != CodeBusy {
		t.Fatalf("got %v", err)
	}
	if w.changes != 0 || w.request == nil {
		t.Fatal("a busy updater must change nothing and keep the request")
	}
}

func TestApplyKeepsTheRequestWhenTheFeedIsUnreachableOrDhowCannotBeQuiet(t *testing.T) {
	for name, setup := range map[string]func(w *world){
		"unreachable": func(w *world) { w.feedErr = updatefeed.ErrUnreachable },
		"not quiet":   func(w *world) { w.release.Contract, w.quiesceErr = true, errors.New("jobs are still running") },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			setup(w)
			if err := apply(t, w); err == nil {
				t.Fatal("expected an error")
			}
			if w.release.Contract {
				if w.serviceOps != 1 {
					t.Fatalf("dhow was stopped for the backup and must be started again once, got %d starts", w.serviceOps)
				}
				w.serviceOps = 0
			}
			assertUntouched(t, w)
			if w.request == nil {
				t.Fatal("the request was consumed, so the next window cannot try again")
			}
		})
	}
}

func TestContractReleaseStopsDhowBeforeTheBackupAndExpandReleaseDoesNot(t *testing.T) {
	for _, contract := range []bool{false, true} {
		w := newWorld(t)
		w.release.Contract = contract
		if err := apply(t, w); err != nil {
			t.Fatal(err)
		}
		quiet := slices.Index(w.trace, "Quiescer.Quiesce")
		backup := indexOf(t, w.trace, "Tools.BackupCreate")
		if contract && (quiet < 0 || quiet > backup) {
			t.Fatalf("the backup ran before dhow was quiet: %v", w.trace)
		}
		if !contract && quiet >= 0 {
			t.Fatalf("an expand release stopped dhow: %v", w.trace)
		}
	}
}

func TestFailingHealthCheckRollsBack(t *testing.T) {
	for _, contract := range []bool{false, true} {
		w := newWorld(t)
		w.newBroken, w.release.Contract = true, contract
		err := apply(t, w)
		if CodeOf(err) != CodeHealthFailed {
			t.Fatalf("contract=%v: %v", contract, err)
		}
		if !bytes.Equal(w.installed, oldBinary) || !w.running || w.runningSha != hashBytes(oldBinary) || w.journal != nil {
			t.Fatalf("contract=%v: the old version is not back", contract)
		}
		if w.status.Result != ResultRolledBack || w.status.Code != CodeHealthFailed || w.status.DatabaseRestored != contract {
			t.Fatalf("contract=%v: status %+v", contract, w.status)
		}
		if w.databaseV2 == contract {
			t.Fatalf("contract=%v: database at v2 is %v", contract, w.databaseV2)
		}
		if !slices.Contains(w.failed, newVersion) {
			t.Fatal("the failed version is not marked")
		}
	}
}

func TestAFailedVersionIsNotTriedAgainByPolicyButTheOwnerMayRetry(t *testing.T) {
	w := newWorld(t)
	w.newBroken = true
	if err := apply(t, w); CodeOf(err) != CodeHealthFailed {
		t.Fatal(err)
	}
	w.request = &Request{Schema: RequestSchema, RequestId: testRequestID, Version: newVersion, Reason: ReasonPolicy}
	if err := apply(t, w); CodeOf(err) != CodeFailedBefore {
		t.Fatalf("policy: %v", err)
	}
	w.newBroken = false
	w.request = &Request{Schema: RequestSchema, RequestId: testRequestID, Version: newVersion, Reason: ReasonUser}
	if err := apply(t, w); err != nil {
		t.Fatalf("user: %v", err)
	}
	if !bytes.Equal(w.installed, newBinary) {
		t.Fatal("the owner's retry did not install")
	}
}

func TestFailingRollbackStopsDhowAndNeedsAttention(t *testing.T) {
	w := newWorld(t)
	w.newBroken, w.prevBroken = true, true
	err := apply(t, w)
	if !errors.Is(err, ErrNeedsAttention) || CodeOf(err) != CodeNeedsAttention {
		t.Fatalf("got %v", err)
	}
	if w.running || w.status.Result != ResultNeedsAttention || len(w.status.Commands) == 0 || w.journal == nil || w.journal.Step != StepAttention {
		t.Fatalf("running=%v status=%+v journal=%+v", w.running, w.status, w.journal)
	}

	w.revive()
	err = w.engine(t, nil).Recover(context.Background(), RecoverOptions{Start: true})
	if !errors.Is(err, ErrNeedsAttention) || w.running || !bytes.Equal(w.installed, newBinary) {
		t.Fatalf("an automatic recover must not retry: %v", err)
	}
	if err := apply(t, w); !errors.Is(err, ErrNeedsAttention) {
		t.Fatalf("a new request must be refused while attention is needed: %v", err)
	}

	w.prevBroken = false
	if err := w.engine(t, nil).Recover(context.Background(), RecoverOptions{Start: true, Manual: true}); err != nil {
		t.Fatal(err)
	}
	if !w.running || !bytes.Equal(w.installed, oldBinary) || w.journal != nil || w.status.Result != ResultRolledBack {
		t.Fatalf("the manual recover did not finish: %+v", w.status)
	}
}

func TestRecoverAtBootDoesNotStartDhow(t *testing.T) {
	w := newWorld(t)
	w.killAt = indexOfRun(t, "Service.Restart")
	if err := apply(t, w); !errors.Is(err, errKilled) {
		t.Fatalf("got %v", err)
	}
	w.revive()
	w.running = false
	if err := w.engine(t, nil).Recover(context.Background(), RecoverOptions{}); err != nil {
		t.Fatal(err)
	}
	if w.running || !bytes.Equal(w.installed, oldBinary) || w.journal != nil {
		t.Fatalf("running=%v journal=%v", w.running, w.journal)
	}
}

func TestRecoverWithoutAJournalDoesNothing(t *testing.T) {
	w := newWorld(t)
	if err := w.engine(t, nil).Recover(context.Background(), RecoverOptions{Start: true}); err != nil {
		t.Fatal(err)
	}
	if w.changes != 0 {
		t.Fatal("recover changed something with no journal")
	}
}

func TestAnUnknownJournalStepNeedsAttention(t *testing.T) {
	w := newWorld(t)
	w.journal = &Journal{Schema: JournalSchema, Step: "teleport", FromSha256: hashBytes(oldBinary)}
	err := w.engine(t, nil).Recover(context.Background(), RecoverOptions{Start: true})
	if !errors.Is(err, ErrNeedsAttention) || w.running {
		t.Fatalf("got %v, running %v", err, w.running)
	}
}

func TestHealthCheckRequiresTheExpectedBinaryAndAStableWindow(t *testing.T) {
	w := newWorld(t)
	w.runningSha = hashBytes(oldBinary)
	e := w.engine(t, nil)
	started := w.now
	if err := e.waitHealthy(context.Background(), hashBytes(oldBinary)); err != nil {
		t.Fatal(err)
	}
	if got := w.now.Sub(started); got < DefaultStableWindow {
		t.Fatalf("it passed after %s, before the %s window", got, DefaultStableWindow)
	}
	started = w.now
	err := e.waitHealthy(context.Background(), hashBytes(newBinary))
	if CodeOf(err) != CodeHealthFailed {
		t.Fatalf("a running binary that is not the target passed: %v", err)
	}
	if got := w.now.Sub(started); got < DefaultHealthDeadline {
		t.Fatalf("it gave up after %s, before %s", got, DefaultHealthDeadline)
	}
}

func TestHealthCheckFailsWhenDhowDropsDuringTheStableWindow(t *testing.T) {
	w := newWorld(t)
	e := w.engine(t, nil)
	sleeps := 0
	e.cfg.Sleep = func(ctx context.Context, d time.Duration) error {
		w.now = w.now.Add(d)
		if sleeps++; sleeps == 5 {
			w.running = false
		}
		return nil
	}
	if err := e.waitHealthy(context.Background(), hashBytes(oldBinary)); CodeOf(err) != CodeHealthFailed {
		t.Fatalf("got %v", err)
	}
}

func indexOfRun(t *testing.T, name string) int {
	t.Helper()
	w := newWorld(t)
	if err := apply(t, w); err != nil {
		t.Fatal(err)
	}
	return indexOf(t, w.trace, name) + 1
}

func TestManualRollbackAndRollbackRequests(t *testing.T) {
	upgraded := func(contract bool) *world {
		w := newWorld(t)
		w.release.Contract = contract
		if err := apply(t, w); err != nil {
			t.Fatal(err)
		}
		w.version = newVersion
		return w
	}
	t.Run("a binary only rollback", func(t *testing.T) {
		w := upgraded(false)
		if err := w.engine(t, nil).Rollback(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(w.installed, oldBinary) || !w.running || w.status.Code != CodeManualRollback || w.databaseV2 == false {
			t.Fatalf("installed old=%v status=%+v", bytes.Equal(w.installed, oldBinary), w.status)
		}
		if err := w.engine(t, nil).Rollback(context.Background(), ""); CodeOf(err) != CodeRollbackNotAllowed {
			t.Fatalf("a second rollback must be refused: %v", err)
		}
	})
	t.Run("a rollback that restores the database needs the version typed", func(t *testing.T) {
		w := upgraded(true)
		if err := w.engine(t, nil).Rollback(context.Background(), "wrong"); CodeOf(err) != CodeConfirmRequired {
			t.Fatalf("got %v", err)
		}
		if !bytes.Equal(w.installed, newBinary) {
			t.Fatal("a refused rollback changed the binary")
		}
		if err := w.engine(t, nil).Rollback(context.Background(), oldVersion); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(w.installed, oldBinary) || w.databaseV2 || !w.status.DatabaseRestored {
			t.Fatalf("status %+v", w.status)
		}
	})
	t.Run("a rollback after the seven days", func(t *testing.T) {
		w := upgraded(false)
		w.now = w.now.Add(DefaultPreviousRetention + time.Hour)
		if err := w.engine(t, nil).Rollback(context.Background(), ""); CodeOf(err) != CodeRollbackNotAllowed {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a manual rollback does not pin the fixed version out", func(t *testing.T) {
		w := upgraded(false)
		if err := w.engine(t, nil).Rollback(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(w.failed, newVersion) {
			t.Fatal("the owner's rollback marked the version as failed")
		}
		w.version = oldVersion
		w.request = &Request{Schema: RequestSchema, RequestId: testRequestID, Version: newVersion, Reason: ReasonPolicy}
		if err := w.engine(t, nil).Apply(context.Background()); err != nil {
			t.Fatalf("the version could not be installed again: %v", err)
		}
	})
	t.Run("the backup of the last update is kept outside the rotation", func(t *testing.T) {
		w := upgraded(true)
		if w.last == nil || !strings.HasPrefix(w.last.Backup, "/previous/") || !w.backups[w.last.Backup] {
			t.Fatalf("last %+v", w.last)
		}
	})
}

func TestACancelledContextAfterTheSwapStillRollsBack(t *testing.T) {
	for _, contract := range []bool{false, true} {
		w := newWorld(t)
		w.release.Contract = contract
		ctx, cancel := context.WithCancel(context.Background())
		e := w.engine(t, nil)
		sleeps := 0
		e.cfg.Sleep = func(ctx context.Context, d time.Duration) error {
			w.now = w.now.Add(d)
			if sleeps++; sleeps == 3 {
				cancel()
			}
			return ctx.Err()
		}
		err := e.Apply(ctx)
		if CodeOf(err) != CodeHealthFailed {
			t.Fatalf("contract=%v: got %v", contract, err)
		}
		if !bytes.Equal(w.installed, oldBinary) || !w.running || w.runningSha != hashBytes(oldBinary) || w.journal != nil {
			t.Fatalf("contract=%v: the old version is not back, status %+v", contract, w.status)
		}
		if w.status.Result != ResultRolledBack || w.databaseV2 == contract {
			t.Fatalf("contract=%v: status %+v database %v", contract, w.status, w.databaseV2)
		}
	}
}

func TestACancelledContextBeforeTheSwapChangesNothing(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := w.engine(t, nil).Apply(ctx)
	if err == nil {
		t.Fatal("expected an error")
	}
	assertUntouched(t, w)
	if w.dryRunStaged {
		t.Fatal("the dry run directory was left behind")
	}
}

func TestARecoverWithACancelledContextStillRestoresThePreviousVersion(t *testing.T) {
	w := newWorld(t)
	w.release.Contract = true
	w.killAt = indexOfRun(t, "Service.Restart")
	if err := apply(t, w); !errors.Is(err, errKilled) {
		t.Fatalf("got %v", err)
	}
	w.revive()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.engine(t, nil).Recover(ctx, RecoverOptions{Start: true}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w.installed, oldBinary) || !w.running || w.journal != nil {
		t.Fatal("the cancelled recover left the update half done")
	}
}

func TestAnUnsafeDirectoryStopsEverythingBeforeTheLock(t *testing.T) {
	w := newWorld(t)
	w.verifyErr = ErrUnsafeDir
	for name, run := range map[string]func(e *Engine) error{
		"apply":    func(e *Engine) error { return e.Apply(context.Background()) },
		"recover":  func(e *Engine) error { return e.Recover(context.Background(), RecoverOptions{Start: true}) },
		"rollback": func(e *Engine) error { return e.Rollback(context.Background(), "") },
	} {
		if err := run(w.engine(t, nil)); CodeOf(err) != CodeUnsafeDirectory {
			t.Fatalf("%s: got %v", name, err)
		}
	}
	if slices.Contains(w.trace, "Locker.Lock") || w.changes != 0 || w.status != nil {
		t.Fatalf("something ran: %v", w.trace)
	}
}

func TestTheStatusCarriesAFixedMessageNeverTheErrorText(t *testing.T) {
	w := newWorld(t)
	w.feedErr = fmt.Errorf("connect to postgres://dhow:%s@db.internal:5432/dhow failed", leakCanary)
	err := apply(t, w)
	if err == nil || !strings.Contains(err.Error(), leakCanary) {
		t.Fatalf("the caller must still get the detail: %v", err)
	}
	if w.status == nil || strings.Contains(w.status.Message, leakCanary) || strings.Contains(w.status.Message, "db.internal") || w.status.Message == "" {
		t.Fatalf("status %+v", w.status)
	}
	for code := range messages {
		if strings.ContainsAny(messages[code], "%\n") {
			t.Fatalf("the message of %s has a format verb or a line break", code)
		}
	}
}

func TestASchemaFloorAboveTheInstalledVersionIsRefused(t *testing.T) {
	w := newWorld(t)
	w.release.SchemaFloor = "1.0.5"
	if err := apply(t, w); CodeOf(err) != CodePreflightFloor {
		t.Fatalf("got %v", err)
	}
	assertUntouched(t, w)
	w = newWorld(t)
	w.release.SchemaFloor = "1.0.0"
	if err := apply(t, w); err != nil {
		t.Fatalf("a floor at the installed version must pass: %v", err)
	}
}

func TestTheDryRunGetsItsOwnDirectoryAndNothingIsLeftBehind(t *testing.T) {
	w := newWorld(t)
	if err := apply(t, w); err != nil {
		t.Fatal(err)
	}
	if indexOf(t, w.trace, "Files.PrepareDryRun") > indexOf(t, w.trace, "Tools.DryRun") || w.dryRunStaged {
		t.Fatalf("dry run staged=%v", w.dryRunStaged)
	}
}

func TestANewerRequestWrittenDuringTheRunIsKept(t *testing.T) {
	w := newWorld(t)
	w.release.Contract = false
	e := w.engine(t, nil)
	e.cfg.Sleep = func(ctx context.Context, d time.Duration) error {
		w.now = w.now.Add(d)
		w.request = &Request{Schema: RequestSchema, RequestId: "0193b0c2-6a1e-7c3e-9a51-3f0f6c1d2b7b", Version: "1.2.0", Reason: ReasonUser}
		return ctx.Err()
	}
	if err := e.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.request == nil || w.request.Version != "1.2.0" {
		t.Fatal("the newer request was consumed with the old one")
	}
}
