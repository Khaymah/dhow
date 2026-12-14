package config

import (
	"time"

	"github.com/Khaymah/dhow/internal/jobspec"
)

const (
	RecoveryInterval    = 30 * time.Second
	RecoveryBatch       = 20
	ProbeLockExpiry     = jobspec.DeployLockTTL + time.Minute
	ProbeRetryAfter     = 15 * time.Minute
	ProbeMaxAttempts    = 4
	RollbackRetryAfter  = time.Minute
	RollbackRetryWindow = 15 * time.Minute
)
