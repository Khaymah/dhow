package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	CredentialBackupKey    = "dhow-backup-key"
	EnvBackupMaxBytes      = "DHOW_BACKUP_MAX_BYTES"
	EnvBackupKeep          = "DHOW_BACKUP_KEEP"
	BackupKeepMax          = 1000
	DefaultBackupDir       = "/var/lib/dhow-update/backups"
	DefaultBackupConfigDir = "/etc/dhow"
	BackupSpaceMargin      = 16 << 20
	BackupMaxConfigBytes   = 64 << 20
	BackupMaxConfigEntries = 20_000
	backupPgConnectTimeout = "PGCONNECT_TIMEOUT=15"
	pgPasswordVariable     = "PGPASSWORD="
)

func BackupKeyCredential(getenv func(string) string) string {
	return credentialPath(getenv(EnvCredentialsDirectory), CredentialBackupKey)
}

var backupChildVariables = []string{"PATH", "HOME", "TMPDIR", "TZ", "LANG", "LC_ALL", "LC_CTYPE", "LC_MESSAGES"}

var containerTools = []string{"docker", "podman"}

var proxyVariables = []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY"}

var secretWords = []string{"SECRET", "PASSWORD", "TOKEN", "PASSPHRASE", "CREDENTIAL"}

func BackupChildEnv(password, tool string) []string {
	var env []string
	if slices.Contains(containerTools, filepath.Base(tool)) {
		env = containerToolEnv()
	} else {
		for _, name := range backupChildVariables {
			if v, ok := os.LookupEnv(name); ok {
				env = append(env, name+"="+v)
			}
		}
	}
	env = append(env, backupPgConnectTimeout)
	if password != "" {
		env = append(env, pgPasswordVariable+password)
	}
	return env
}

func containerToolEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !withheldFromContainerTool(strings.ToUpper(name)) {
			env = append(env, kv)
		}
	}
	return env
}

func withheldFromContainerTool(name string) bool {
	if strings.HasPrefix(name, "PG") || slices.Contains(proxyVariables, name) {
		return true
	}
	if name == EnvSecretKey || name == EnvDatabaseURL || (strings.HasPrefix(name, "DHOW_") && strings.Contains(name, "KEY")) {
		return true
	}
	return slices.ContainsFunc(secretWords, func(w string) bool { return strings.Contains(name, w) })
}

type BackupLimits struct {
	MaxBytes uint64
	Keep     int
}

func LoadBackupLimits(getenv func(string) string) (BackupLimits, error) {
	var limits BackupLimits
	var errs []error
	if v := strings.TrimSpace(getenv(EnvBackupMaxBytes)); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil || n == 0 {
			errs = append(errs, fmt.Errorf("%s: must be a whole number of bytes above zero, or empty for no limit", EnvBackupMaxBytes))
		}
		limits.MaxBytes = n
	}
	if v := strings.TrimSpace(getenv(EnvBackupKeep)); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > BackupKeepMax {
			errs = append(errs, fmt.Errorf("%s: must be a whole number from 1 to %d, or empty to keep every backup", EnvBackupKeep, BackupKeepMax))
		} else {
			limits.Keep = n
		}
	}
	if len(errs) > 0 {
		return BackupLimits{}, errors.Join(errs...)
	}
	return limits, nil
}
