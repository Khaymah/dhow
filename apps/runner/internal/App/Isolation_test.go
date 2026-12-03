package app

import (
	"testing"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

func TestGVisorIsNeverAdvertised(t *testing.T) {
	for _, driver := range []string{config.DriverPodman, config.DriverKubernetes, config.DriverFake} {
		levels := driverIsolation(config.Config{Driver: driver})
		if len(levels) != 1 || levels[0] != runnerv1.Isolation_ISOLATION_CONTAINER {
			t.Fatalf("%s advertises %v, want only container", driver, levels)
		}
	}
}
