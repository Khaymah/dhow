package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
)

func TestIODefaults(t *testing.T) {
	cfg, err := load(t, base(t), false, big8())
	require.NoError(t, err)
	assert.Equal(t, config.DefaultIOBps, cfg.IO.Bps)
	assert.EqualValues(t, config.DefaultIOIops, cfg.IO.Iops)
	assert.Empty(t, cfg.IO.Device)
}

func TestIOSettings(t *testing.T) {
	cases := []struct {
		name string
		set  map[string]string
		ok   bool
	}{
		{"sizes and counts", map[string]string{config.EnvIOBps: "64MiB", config.EnvIOIops: "2000"}, true},
		{"a device", map[string]string{config.EnvIODevice: "/dev/nvme0n1"}, true},
		{"bytes below the floor", map[string]string{config.EnvIOBps: "1024"}, false},
		{"bytes above the ceiling", map[string]string{config.EnvIOBps: "17GiB"}, false},
		{"not a size", map[string]string{config.EnvIOBps: "fast"}, false},
		{"zero operations", map[string]string{config.EnvIOIops: "0"}, false},
		{"too many operations", map[string]string{config.EnvIOIops: "1000001"}, false},
		{"not a number", map[string]string{config.EnvIOIops: "many"}, false},
		{"a relative device", map[string]string{config.EnvIODevice: "sda"}, false},
		{"a device outside /dev", map[string]string{config.EnvIODevice: "/etc/passwd"}, false},
		{"a device that climbs out of /dev", map[string]string{config.EnvIODevice: "/dev/../etc/passwd"}, false},
		{"a device with a colon", map[string]string{config.EnvIODevice: "/dev/block/8:0"}, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			e := base(t)
			for k, v := range tt.set {
				e[k] = v
			}
			_, err := load(t, e, false, big8())
			if tt.ok {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			for k := range tt.set {
				assert.Contains(t, err.Error(), k)
			}
		})
	}
}
