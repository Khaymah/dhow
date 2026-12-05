package updater

import (
	"context"
	"testing"
	"time"
)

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
