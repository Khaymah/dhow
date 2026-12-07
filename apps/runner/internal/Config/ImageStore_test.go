package config_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
)

func TestImageStoreLimitsHaveSafeDefaults(t *testing.T) {
	cfg, err := load(t, base(t), false, big8())
	require.NoError(t, err)
	assert.Equal(t, config.DefaultImageStoreMax, cfg.ImageStoreMax)
	assert.Equal(t, config.DefaultImageMaxAge, cfg.ImageMaxAge)
}

func TestImageStoreLimitsAreValidated(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		value string
		ok    bool
	}{
		{"size in GiB", config.EnvImageStoreMax, "50GiB", true},
		{"size at the lower bound", config.EnvImageStoreMax, "1GiB", true},
		{"size in bytes", config.EnvImageStoreMax, "2147483648", true},
		{"size zero", config.EnvImageStoreMax, "0", false},
		{"size below the lower bound", config.EnvImageStoreMax, "512MiB", false},
		{"size above the upper bound", config.EnvImageStoreMax, "3TiB", false},
		{"size negative", config.EnvImageStoreMax, "-1GiB", false},
		{"size not a number", config.EnvImageStoreMax, "lots", false},
		{"age in days as hours", config.EnvImageMaxAge, "72h", true},
		{"age at the lower bound", config.EnvImageMaxAge, "1h", true},
		{"age zero", config.EnvImageMaxAge, "0s", false},
		{"age below the lower bound", config.EnvImageMaxAge, "30m", false},
		{"age above the upper bound", config.EnvImageMaxAge, "2400h", false},
		{"age negative", config.EnvImageMaxAge, "-24h", false},
		{"age not a duration", config.EnvImageMaxAge, "a week", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := base(t)
			e[c.key] = c.value
			cfg, err := load(t, e, false, big8())
			if !c.ok {
				require.Error(t, err)
				assert.Contains(t, err.Error(), c.key)
				return
			}
			require.NoError(t, err)
			if c.key == config.EnvImageMaxAge {
				want, parseErr := time.ParseDuration(c.value)
				require.NoError(t, parseErr)
				assert.Equal(t, want, cfg.ImageMaxAge)
			}
		})
	}
}
