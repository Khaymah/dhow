package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func TestLoadBackupLimits(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    config.BackupLimits
		wantErr []string
	}{
		{"unset means no limit and no pruning", map[string]string{}, config.BackupLimits{}, nil},
		{"both", map[string]string{config.EnvBackupMaxBytes: "1073741824", config.EnvBackupKeep: "7"}, config.BackupLimits{MaxBytes: 1 << 30, Keep: 7}, nil},
		{"spaces are trimmed", map[string]string{config.EnvBackupKeep: " 3 "}, config.BackupLimits{Keep: 3}, nil},
		{"the largest keep", map[string]string{config.EnvBackupKeep: "1000"}, config.BackupLimits{Keep: 1000}, nil},
		{"zero keep is refused, it would delete everything", map[string]string{config.EnvBackupKeep: "0"}, config.BackupLimits{}, []string{config.EnvBackupKeep}},
		{"negative keep", map[string]string{config.EnvBackupKeep: "-1"}, config.BackupLimits{}, []string{config.EnvBackupKeep}},
		{"keep above the cap", map[string]string{config.EnvBackupKeep: "1001"}, config.BackupLimits{}, []string{config.EnvBackupKeep}},
		{"keep is not a number", map[string]string{config.EnvBackupKeep: "seven"}, config.BackupLimits{}, []string{config.EnvBackupKeep}},
		{"zero limit", map[string]string{config.EnvBackupMaxBytes: "0"}, config.BackupLimits{}, []string{config.EnvBackupMaxBytes}},
		{"a unit suffix", map[string]string{config.EnvBackupMaxBytes: "10GiB"}, config.BackupLimits{}, []string{config.EnvBackupMaxBytes}},
		{"overflow", map[string]string{config.EnvBackupMaxBytes: "99999999999999999999999"}, config.BackupLimits{}, []string{config.EnvBackupMaxBytes}},
		{"both wrong", map[string]string{config.EnvBackupMaxBytes: "x", config.EnvBackupKeep: "y"}, config.BackupLimits{}, []string{config.EnvBackupMaxBytes, config.EnvBackupKeep}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := config.LoadBackupLimits(env(tt.env))
			if len(tt.wantErr) > 0 {
				require.Error(t, err)
				for _, name := range tt.wantErr {
					assert.Contains(t, err.Error(), name)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
