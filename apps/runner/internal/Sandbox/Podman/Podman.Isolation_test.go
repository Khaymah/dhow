package podman

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	sandbox "github.com/Khaymah/dhow/apps/runner/internal/Sandbox"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

func TestAGVisorGrantIsRefusedBeforePodmanIsCalled(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "calls")
	script := filepath.Join(dir, "podman")
	body := "#!/bin/sh\necho \"$@\" >> " + marker + "\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	d := &Driver{binary: script, levels: []runnerv1.Isolation{runnerv1.Isolation_ISOLATION_CONTAINER}}
	spec := sandbox.PrepareSpec{Isolation: runnerv1.Isolation_ISOLATION_GVISOR, Image: "registry.example.com/app:1"}
	_, err := d.Prepare(context.Background(), spec)
	if !errors.Is(err, ErrIsolationUnsupported) {
		t.Fatalf("got %v, want ErrIsolationUnsupported", err)
	}
	if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("podman was called")
	}
}
