package updater

import (
	"bytes"
	"context"
	"testing"
)

type scenario struct {
	name     string
	contract bool
	broken   bool
	finishes bool
}

func assertConverged(t *testing.T, w *world, sc scenario, killedAt int, op string) {
	t.Helper()
	where := func(msg string) {
		t.Helper()
		t.Fatalf("%s: killed before op %d (%s): %s", sc.name, killedAt, op, msg)
	}
	if w.journal != nil {
		where("the journal is still open")
	}
	isOld, isNew := bytes.Equal(w.installed, oldBinary), bytes.Equal(w.installed, newBinary)
	if isOld == isNew {
		where("the installed binary is neither the old nor the new one")
	}
	if !w.running || w.runningSha != hashBytes(w.installed) {
		where("the service is not running the installed binary")
	}
	if len(w.staged) != 0 {
		where("the stage is not empty")
	}
	if w.status == nil {
		if !isOld || w.databaseV2 || len(w.previous) != 0 {
			where("something changed and there is no status")
		}
		return
	}
	switch {
	case isNew && (w.status.Result != ResultOK || w.last == nil || w.last.To != newVersion || !w.databaseV2):
		where("on the new version without an ok status, a record of it, or its database")
	case isNew && sc.broken:
		where("a broken release ended on the new version")
	case isOld && w.status.Result == ResultOK:
		where("on the old version with an ok status")
	case isOld && sc.contract && w.databaseV2:
		where("a contract release left its database behind on the old binary")
	}
}

func TestKillAtEveryOperationEndsOnTheOldOrTheNewVersion(t *testing.T) {
	scenarios := []scenario{
		{name: "expand release", finishes: true},
		{name: "contract release", contract: true, finishes: true},
		{name: "release that fails its health check", broken: true},
		{name: "contract release that fails its health check", contract: true, broken: true},
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			full := newWorld(t)
			full.release.Contract, full.newBroken = sc.contract, sc.broken
			_ = apply(t, full)
			points := len(full.trace)
			if points < 20 {
				t.Fatalf("only %d operations, the sweep proves little", points)
			}
			for _, name := range []string{"Tools.BackupCreate", "Tools.DryRun", "Files.SavePrevious", "Store.WriteJournal(swap)", "Files.Install", "Service.Restart", "Probe.Ready"} {
				indexOf(t, full.trace, name)
			}
			newWins := 0
			for n := 1; n <= points; n++ {
				w := newWorld(t)
				w.release.Contract, w.newBroken, w.killAt = sc.contract, sc.broken, n
				_ = apply(t, w)
				op := "?"
				if len(w.trace) >= n {
					op = w.trace[n-1]
				}
				if !w.killed {
					t.Fatalf("%s: the kill at op %d never fired", sc.name, n)
				}
				w.revive()
				if err := w.engine(t, nil).Recover(context.Background(), RecoverOptions{Start: true}); err != nil {
					t.Fatalf("%s: kill before op %d (%s): recover: %v", sc.name, n, op, err)
				}
				assertConverged(t, w, sc, n, op)
				if bytes.Equal(w.installed, newBinary) {
					newWins++
				}
			}
			t.Logf("%d kill points, %d ended on the new version", points, newWins)
			if sc.finishes && newWins == 0 {
				t.Fatal("no kill point ended on the new version, so the commit is never reached")
			}
			if !sc.finishes && newWins != 0 {
				t.Fatalf("%d kill points ended on a version that fails its health check", newWins)
			}
		})
	}
}

func TestKillDuringRecoveryStillConverges(t *testing.T) {
	probe := newWorld(t)
	probe.release.Contract, probe.newBroken = true, true
	_ = apply(t, probe)
	swapAt := indexOf(t, probe.trace, "Service.Restart") + 2
	for n := 1; n <= 40; n++ {
		w := newWorld(t)
		w.release.Contract, w.newBroken, w.killAt = true, true, swapAt
		_ = apply(t, w)
		w.revive()
		w.killAt = n
		_ = w.engine(t, nil).Recover(context.Background(), RecoverOptions{Start: true})
		w.revive()
		if err := w.engine(t, nil).Recover(context.Background(), RecoverOptions{Start: true}); err != nil {
			t.Fatalf("second recover after a kill at op %d: %v", n, err)
		}
		assertConverged(t, w, scenario{name: "recover twice", contract: true, broken: true}, n, "recover")
	}
}
