package config_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func names(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		out = append(out, name)
	}
	return out
}

func TestTheBackupToolsDoNotInheritProxyVariables(t *testing.T) {
	t.Setenv("DHOW_SECRET_KEY", "canary-secret-key-canary-secret-key")
	t.Setenv("DHOW_DATABASE_URL", "postgres://db/x?marker=canary")
	t.Setenv("HTTPS_PROXY", "https://proxy.example:3128/canary")
	t.Setenv("https_proxy", "https://proxy.example:3128")
	t.Setenv("HTTP_PROXY", "http://proxy.example:3128")
	t.Setenv("ALL_PROXY", "socks5://proxy.example:1080")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "canary")
	t.Setenv("PGHOST", "elsewhere")
	t.Setenv("DOCKER_HOST", "tcp://docker.example:2375")
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("LANG", "C.UTF-8")
	env := config.BackupChildEnv("pw", "pg_dump")
	assert.ElementsMatch(t, []string{"PATH", "LANG", "PGCONNECT_TIMEOUT", "PGPASSWORD"}, namesWithoutOptional(env))
	for _, kv := range env {
		assert.NotContains(t, kv, "canary")
	}
	assert.Contains(t, env, "PATH=/usr/bin")
	assert.Contains(t, env, "PGPASSWORD=pw")
}

func namesWithoutOptional(env []string) []string {
	var out []string
	for _, name := range names(env) {
		if name != "HOME" && name != "TMPDIR" && name != "TZ" {
			out = append(out, name)
		}
	}
	return out
}

func TestOnlyAContainerToolGetsItsContainerVariables(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://docker.example:2375")
	t.Setenv("DHOW_SECRET_KEY", "canary-secret-key-canary-secret-key")
	t.Setenv("HTTPS_PROXY", "https://proxy.example:3128")
	assert.Contains(t, config.BackupChildEnv("", "/usr/bin/docker"), "DOCKER_HOST=tcp://docker.example:2375")
	assert.Contains(t, config.BackupChildEnv("", "podman"), "DOCKER_HOST=tcp://docker.example:2375")
	assert.NotContains(t, names(config.BackupChildEnv("", "pg_dump")), "DOCKER_HOST")
	for _, tool := range []string{"docker", "pg_dump"} {
		got := names(config.BackupChildEnv("", tool))
		assert.NotContains(t, got, "DHOW_SECRET_KEY")
		assert.NotContains(t, got, "HTTPS_PROXY")
	}
}

func TestAContainerToolKeepsTheOperatorEnvironmentButNoSecretDatabaseOrProxyVariable(t *testing.T) {
	t.Setenv("COMPOSE_PROJECT_NAME", "dhow-m9")
	t.Setenv("DHOW_DEMO_PORT", "8790")
	t.Setenv("DOCKER_HOST", "unix:///run/docker.sock")
	withheld := map[string]string{
		"DHOW_SECRET_KEY":       "canary-secret-key-canary-secret-key",
		"DHOW_DATABASE_URL":     "postgres://db/x?marker=canary",
		"DHOW_BACKUP_KEY_FILE":  "/canary",
		"DHOW_SMTP_PASSWORD":    "canary",
		"GITHUB_TOKEN":          "canary",
		"AWS_SECRET_ACCESS_KEY": "canary",
		"PGHOST":                "canary",
		"https_proxy":           "https://canary.example:3128",
		"NO_PROXY":              "canary.example",
	}
	for name, value := range withheld {
		t.Setenv(name, value)
	}
	env := config.BackupChildEnv("pw", "/usr/bin/docker")
	got := names(env)
	for _, name := range []string{"COMPOSE_PROJECT_NAME", "DHOW_DEMO_PORT", "DOCKER_HOST", "PGPASSWORD", "PGCONNECT_TIMEOUT"} {
		assert.Contains(t, got, name)
	}
	for name := range withheld {
		assert.NotContains(t, got, name)
	}
	for _, kv := range env {
		assert.NotContains(t, kv, "canary")
	}
}
