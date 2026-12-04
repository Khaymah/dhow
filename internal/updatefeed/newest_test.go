package updatefeed_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

func TestCompareVersionsFollowsSemanticVersioning(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.4", "1.2.3", 1},
		{"1.10.0", "1.9.0", 1},
		{"2.0.0", "1.99.99", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0-rc.2", "1.0.0-rc.10", -1},
		{"1.0.0-rc.1", "1.0.0-rc.1.1", -1},
		{"1.0.0-1", "1.0.0-rc", -1},
		{"1.0.0-beta", "1.0.0-alpha", 1},
	}
	for _, tt := range tests {
		got, err := updatefeed.CompareVersions(tt.a, tt.b)
		require.NoError(t, err)
		assert.Equal(t, tt.want, got, tt.a+" vs "+tt.b)
		back, err := updatefeed.CompareVersions(tt.b, tt.a)
		require.NoError(t, err)
		assert.Equal(t, -tt.want, back)
	}
	for _, bad := range []string{"", "dev", "1.2", "v1.2.3", "01.2.3"} {
		_, err := updatefeed.CompareVersions(bad, "1.0.0")
		assert.ErrorIs(t, err, updatefeed.ErrMalformed, bad)
	}
}

func TestNewestReleaseReadsOnlyReleaseFilesOfTheChannel(t *testing.T) {
	targets := map[string]updatefeed.Target{
		"v0.9.0/dhow-release.json":       {},
		"v0.10.0/dhow-release.json":      {},
		"v0.11.0-rc.1/dhow-release.json": {},
		"v0.12.0/SHA256SUMS":             {},
		"vx.y.z/dhow-release.json":       {},
		"v0.13.0/dhow-server_linux.tgz":  {},
	}
	got, ok := updatefeed.NewestRelease(targets, updatefeed.ChannelStable)
	assert.True(t, ok)
	assert.Equal(t, "0.10.0", got)
	got, ok = updatefeed.NewestRelease(targets, updatefeed.ChannelRC)
	assert.True(t, ok)
	assert.Equal(t, "0.11.0-rc.1", got)
	_, ok = updatefeed.NewestRelease(nil, updatefeed.ChannelStable)
	assert.False(t, ok)
}
