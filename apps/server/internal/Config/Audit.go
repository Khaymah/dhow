package config

import (
	"errors"
	"strconv"
	"strings"
)

const (
	EnvAuditRetentionDays = "DHOW_AUDIT_RETENTION_DAYS"

	AuditRetentionDefault = 90
	AuditRetentionMin     = 90
	AuditRetentionMax     = 3650

	AuditChainInstance  = "instance"
	AuditChainOrgPrefix = "org:"
)

type Audit struct {
	RetentionDays int
}

func DefaultAudit() Audit { return Audit{RetentionDays: AuditRetentionDefault} }

func loadAudit(getenv func(string) string) (Audit, []error) {
	out := DefaultAudit()
	v := strings.TrimSpace(getenv(EnvAuditRetentionDays))
	if v == "" {
		return out, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < AuditRetentionMin || n > AuditRetentionMax {
		return out, []error{errors.New(EnvAuditRetentionDays + ": must be a whole number of days from " +
			strconv.Itoa(AuditRetentionMin) + " to " + strconv.Itoa(AuditRetentionMax))}
	}
	out.RetentionDays = n
	return out, nil
}
