package models

import (
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

type Status struct {
	Enabled            bool
	Policy             string
	EffectivePolicy    string
	Window             string
	Channel            string
	Mirror             bool
	Proxy              bool
	CurrentVersion     string
	Latest             *updatefeed.Release
	Available          bool
	CheckedAt          *time.Time
	VerifiedAt         *time.Time
	NextCheckAt        *time.Time
	TimestampExpiresAt *time.Time
	LastErrorCode      string
	Stale              bool
	Expired            bool
	ClockSkewed        bool
	ClockSkewSeconds   int32
	StateReset         bool
	Apply              Apply
}

const (
	ApplyNative = "native"
	ApplyManual = "manual"

	ApplyIdle           = "idle"
	ApplyPending        = "pending"
	ApplyRunning        = "running"
	ApplySucceeded      = "succeeded"
	ApplyFailed         = "failed"
	ApplyRolledBack     = "rolled_back"
	ApplyNeedsAttention = "needs_attention"
)

type Apply struct {
	Mode             string
	State            string
	Step             string
	From             string
	To               string
	Code             string
	DatabaseRestored bool
	StartedAt        *time.Time
	FinishedAt       *time.Time
	RollbackUntil    *time.Time
	Commands         []string
	RollbackCommand  string
}
