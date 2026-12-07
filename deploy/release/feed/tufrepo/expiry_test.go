package tufrepo_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo/feedtest"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

func TestTheFreshnessCheckOpensAnIssueUnder48Hours(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	expires := start.Add(tufrepo.TimestampLifetime)

	cases := []struct {
		name   string
		now    time.Time
		issue  bool
		resign bool
	}{
		{"fresh", start.Add(24 * time.Hour), false, false},
		{"just over 48 hours left", expires.Add(-48*time.Hour - time.Minute), false, false},
		{"just under 48 hours left", expires.Add(-48*time.Hour + time.Minute), true, true},
		{"one hour left", expires.Add(-time.Hour), true, true},
		{"already expired", expires.Add(time.Hour), true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			report, err := tufrepo.CheckExpiry(feed.Dir, c.now)
			require.NoError(t, err)
			assert.Equal(t, c.issue, report.Issue != nil)
			assert.Equal(t, c.resign, report.NeedsResign)
			if c.issue {
				assert.Contains(t, report.Issue.Body, "timestamp")
				assert.Contains(t, report.Issue.Body, "release-keys.md")
			}
		})
	}
}

func TestTheFreshnessCheckWatchesTheOfflineRolesToo(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	late := start.Add(tufrepo.TargetsLifetime - 20*24*time.Hour)
	feed.Online(late)
	report, err := tufrepo.CheckExpiry(feed.Dir, late)
	require.NoError(t, err)
	require.NotNil(t, report.Issue)
	assert.False(t, report.NeedsResign, "only the offline targets are low, and the online job cannot sign them")
	assert.Contains(t, report.Issue.Body, "| targets |")
	assert.NotContains(t, report.Issue.Body, "| timestamp |")
}

func TestAMissingFeedIsReportedAsLow(t *testing.T) {
	report, err := tufrepo.CheckExpiry(t.TempDir(), start)
	require.NoError(t, err)
	require.NotNil(t, report.Issue)
	assert.True(t, report.NeedsResign)
	assert.Contains(t, report.Issue.Body, "missing")
}

func TestRenewedTargetsKeepTheFeedValidPastTheFirstExpiry(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	later := start.Add(170 * 24 * time.Hour)
	unsigned, err := tufrepo.RenewTargets(feed.Read("1.targets.json"), later)
	require.NoError(t, err)
	signed, version, err := tufrepo.SignTargets(unsigned, feed.Targets, feed.Root, later)
	require.NoError(t, err)
	feed.Write(tufrepo.VersionedName(version, "targets"), signed)
	feed.Online(later)
	result, err := tufrepo.Verify(context.Background(), tufrepo.DirSource{Dir: feed.Dir}, feed.Root, later.Add(24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.State.TargetsVersion)
	assert.Contains(t, result.Targets, "v1.0.0/dhow-release.json")
}

func TestTheMonitorFindsATargetThatDiffersFromTheSignedSums(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	sums := t.TempDir()
	dist := feed.Dist("1.0.0")
	require.NoError(t, os.MkdirAll(filepath.Join(sums, "v1.0.0"), 0o755))
	good, err := os.ReadFile(filepath.Join(dist, "SHA256SUMS"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(sums, "v1.0.0", "SHA256SUMS"), good, 0o600))
	releaseFile := feed.Asset("v1.0.0/dhow-release.json")
	require.NoError(t, os.WriteFile(filepath.Join(sums, "v1.0.0", "dhow-release.json"), releaseFile, 0o600))

	problems, issue, err := tufrepo.Monitor(context.Background(), feed.Dir, sums, feed.Root, start)
	require.NoError(t, err)
	assert.Empty(t, problems)
	assert.Nil(t, issue)

	lines := strings.Split(strings.TrimSpace(string(good)), "\n")
	lines[0] = strings.Repeat("0", 64) + lines[0][64:]
	require.NoError(t, os.WriteFile(filepath.Join(sums, "v1.0.0", "SHA256SUMS"), []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	problems, issue, err = tufrepo.Monitor(context.Background(), feed.Dir, sums, feed.Root, start)
	require.NoError(t, err)
	assert.Len(t, problems, 2)
	require.NotNil(t, issue)
	assert.Contains(t, issue.Body, "release-keys.md")

	require.NoError(t, os.Remove(filepath.Join(sums, "v1.0.0", "SHA256SUMS")))
	problems, _, err = tufrepo.Monitor(context.Background(), feed.Dir, sums, feed.Root, start)
	require.NoError(t, err)
	assert.NotEmpty(t, problems)

	require.NoError(t, os.WriteFile(filepath.Join(sums, "v1.0.0", "SHA256SUMS"), good, 0o600))
	other := strings.Replace(string(releaseFile), "ghcr.io/khaymah/dhow", "ghcr.io/example/other", 1)
	require.NoError(t, os.WriteFile(filepath.Join(sums, "v1.0.0", "dhow-release.json"), []byte(other), 0o600))
	problems, _, err = tufrepo.Monitor(context.Background(), feed.Dir, sums, feed.Root, start)
	require.NoError(t, err)
	assert.Contains(t, strings.Join(problems, ";"), "is not the signed one")

	require.NoError(t, os.Remove(filepath.Join(sums, "v1.0.0", "dhow-release.json")))
	problems, _, err = tufrepo.Monitor(context.Background(), feed.Dir, sums, feed.Root, start)
	require.NoError(t, err)
	assert.Contains(t, strings.Join(problems, ";"), "has no dhow-release.json")
	require.NoError(t, os.WriteFile(filepath.Join(sums, "v1.0.0", "dhow-release.json"), releaseFile, 0o600))
	lines, err = tufrepo.Images(context.Background(), feed.Dir, sums, feed.Root, start)
	require.NoError(t, err)
	assert.Equal(t, []string{"v1.0.0 ghcr.io/khaymah/dhow@sha256:" + strings.Repeat("a", 64)}, lines)

	_, _, err = tufrepo.Monitor(context.Background(), feed.Dir, sums, feed.Root, start.Add(30*24*time.Hour))
	assert.ErrorIs(t, err, updatefeed.ErrExpired)
}

func TestCompareIgnoresTheReleaseFileAndReadsEveryTag(t *testing.T) {
	targets := map[string]updatefeed.Target{
		"v1.0.0/dhow-release.json":               {Sha256: "x"},
		"v1.0.0/dhow-server_1.0.0_linux_amd64.t": {Sha256: strings.Repeat("a", 64)},
		"v1.1.0-rc.1/dhow_1.1.0-rc.1_linux.t":    {Sha256: strings.Repeat("b", 64)},
		"nonsense":                               {Sha256: "x"},
	}
	assert.Equal(t, []string{"v1.0.0", "v1.1.0-rc.1"}, tufrepo.Tags(targets))
	sums := map[string]map[string]string{
		"v1.0.0":      {"dhow-server_1.0.0_linux_amd64.t": strings.Repeat("a", 64)},
		"v1.1.0-rc.1": {"dhow_1.1.0-rc.1_linux.t": strings.Repeat("c", 64)},
	}
	problems := tufrepo.Compare(targets, sums, nil)
	assert.Contains(t, problems, "nonsense is not a release path")
	assert.Contains(t, problems, "v1.1.0-rc.1/dhow_1.1.0-rc.1_linux.t does not match the signed SHA256SUMS of v1.1.0-rc.1")
	assert.Contains(t, problems, "v1.0.0 has no dhow-release.json to compare")
}
