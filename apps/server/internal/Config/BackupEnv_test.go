package config_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func TestTheBackupToolsDoNotInheritProxyVariables(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "https://user:token@proxy.example:3128")
	t.Setenv("https_proxy", "https://proxy.example:3128")
	t.Setenv("HTTP_PROXY", "http://proxy.example:3128")
	t.Setenv("ALL_PROXY", "socks5://proxy.example:1080")
	t.Setenv("PGHOST", "elsewhere")
	t.Setenv("DHOW_BACKUP_TEST_KEEP", "yes")
	env := config.BackupChildEnv("pw")
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		assert.NotContains(t, []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "ALL_PROXY", "PGHOST"}, name)
	}
	assert.Contains(t, env, "DHOW_BACKUP_TEST_KEEP=yes")
	assert.Contains(t, env, "PGPASSWORD=pw")
}
