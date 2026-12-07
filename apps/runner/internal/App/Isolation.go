package app

import (
	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

func driverIsolation(_ config.Config) []runnerv1.Isolation {
	return []runnerv1.Isolation{runnerv1.Isolation_ISOLATION_CONTAINER}
}
