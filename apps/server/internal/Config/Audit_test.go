package config_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func TestAuditRetentionDays(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    int
		wantErr bool
	}{
		{"unset keeps the Community default", "", config.AuditRetentionDefault, false},
		{"the minimum", strconv.Itoa(config.AuditRetentionMin), config.AuditRetentionMin, false},
		{"a longer period", "365", 365, false},
		{"the maximum", strconv.Itoa(config.AuditRetentionMax), config.AuditRetentionMax, false},
		{"spaces around the number", " 180 ", 180, false},
		{"below the minimum", strconv.Itoa(config.AuditRetentionMin - 1), 0, true},
		{"zero does not mean forever", "0", 0, true},
		{"negative", "-1", 0, true},
		{"above the maximum", strconv.Itoa(config.AuditRetentionMax + 1), 0, true},
		{"not a number", "ninety", 0, true},
		{"a fraction", "90.5", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := valid()
			m[config.EnvAuditRetentionDays] = tt.value
			cfg, err := config.Load(env(m))
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), config.EnvAuditRetentionDays)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Audit.RetentionDays)
		})
	}
}

func TestTheAuditFloorIsTheCommunityDefault(t *testing.T) {
	assert.Equal(t, 90, config.AuditRetentionMin)
	assert.Equal(t, config.AuditRetentionMin, config.AuditRetentionDefault)
}
