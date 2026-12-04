package updater

import (
	"bytes"
	"context"
	"testing"
)

func TestRecoveryAtBootDoesNotStopOrStartDhowButStillRestoresTheDatabase(t *testing.T) {
	probe := newWorld(t)
	probe.release.Contract, probe.newBroken = true, true
	_ = apply(t, probe)
	killAt := indexOf(t, probe.trace, "Service.Restart") + 2

	w := newWorld(t)
	w.release.Contract, w.newBroken, w.killAt = true, true, killAt
	_ = apply(t, w)
	w.revive()
	w.running = false
	before := len(w.trace)
	if err := w.engine(t, nil).Recover(context.Background(), RecoverOptions{Start: false}); err != nil {
		t.Fatal(err)
	}
	for _, name := range w.trace[before:] {
		if name == "Service.Stop" || name == "Service.Restart" {
			t.Fatalf("boot recovery called %s, which would cancel or deadlock the start of dhow: %v", name, w.trace[before:])
		}
	}
	if !bytes.Equal(w.installed, oldBinary) || w.databaseV2 || w.journal != nil {
		t.Fatalf("boot recovery left the binary, the database or the journal wrong: databaseV2=%v journal=%v", w.databaseV2, w.journal)
	}
}
