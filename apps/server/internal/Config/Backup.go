package config

import (
	"os"
	"strings"
)

const (
	CredentialBackupKey    = "dhow-backup-key"
	DefaultBackupDir       = "/var/lib/dhow-update/backups"
	DefaultBackupConfigDir = "/etc/dhow"
	BackupSpaceMargin      = 16 << 20
	BackupMaxConfigBytes   = 64 << 20
	BackupMaxConfigEntries = 20_000
	backupPgConnectTimeout = "PGCONNECT_TIMEOUT=15"
	pgVariablePrefix       = "PG"
	pgPasswordVariable     = "PGPASSWORD="
)

func BackupKeyCredential(getenv func(string) string) string {
	return credentialPath(getenv(EnvCredentialsDirectory), CredentialBackupKey)
}

func BackupChildEnv(password string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, pgVariablePrefix) {
			env = append(env, kv)
		}
	}
	env = append(env, backupPgConnectTimeout)
	if password != "" {
		env = append(env, pgPasswordVariable+password)
	}
	return env
}
