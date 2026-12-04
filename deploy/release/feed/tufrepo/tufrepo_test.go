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

var start = time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)

func TestPassphraseNeedsSevenWords(t *testing.T) {
	assert.ErrorIs(t, tufrepo.CheckPassphrase("one two three four five six"), tufrepo.ErrPassphrase)
	assert.ErrorIs(t, tufrepo.CheckPassphrase(""), tufrepo.ErrPassphrase)
	assert.NoError(t, tufrepo.CheckPassphrase(feedtest.PassphraseText))
}

func TestSealedKeysOpenOnlyWithThePassphrase(t *testing.T) {
	key, err := tufrepo.GenerateKey()
	require.NoError(t, err)
	sealed, err := tufrepo.Seal(key, feedtest.PassphraseText, tufrepo.MinWorkFactor)
	require.NoError(t, err)
	assert.NotContains(t, string(sealed), tufrepo.EncodeSeed(key))
	opened, err := tufrepo.Open(sealed, feedtest.PassphraseText)
	require.NoError(t, err)
	assert.True(t, key.Equal(opened))
	_, err = tufrepo.Open(sealed, "one two three four five six seven")
	assert.ErrorIs(t, err, tufrepo.ErrKeyFile)
	_, err = tufrepo.Open([]byte("not an age file"), feedtest.PassphraseText)
	assert.ErrorIs(t, err, tufrepo.ErrKeyFile)
	_, err = tufrepo.Seal(key, "short phrase", tufrepo.MinWorkFactor)
	assert.ErrorIs(t, err, tufrepo.ErrPassphrase)
	_, err = tufrepo.Seal(key, feedtest.PassphraseText, 5)
	assert.Error(t, err)
}

func TestSeedsAreParsedStrictly(t *testing.T) {
	for _, bad := range []string{"", "zz", strings.Repeat("a", 63), strings.Repeat("a", 66)} {
		_, err := tufrepo.ParseSeed(bad)
		assert.ErrorIs(t, err, tufrepo.ErrKeyFile, bad)
	}
}

func TestInitKeysWritesACeremonyThatVerifies(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "usb")
	result, err := tufrepo.InitKeys(tufrepo.InitOptions{Dir: dir, Passphrase: feedtest.PassphraseText, WorkFactor: tufrepo.MinWorkFactor, Now: start})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"1.root.json", "SHA256SUMS", "online/snapshot.key", "online/timestamp.key", "public-keys.txt",
		"root-1.key.age", "root-2.key.age", "targets.key.age",
	}, result.Files)
	for _, name := range result.Files {
		info, err := os.Stat(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), name)
	}
	root, err := os.ReadFile(filepath.Join(dir, tufrepo.RootFile))
	require.NoError(t, err)
	test, err := updatefeed.IsTestRoot(root)
	require.NoError(t, err)
	assert.False(t, test)
	_, err = updatefeed.New(updatefeed.Options{Root: root, Metadata: tufrepo.DirSource{Dir: dir}})
	require.NoError(t, err)
	sums, err := os.ReadFile(filepath.Join(dir, tufrepo.SumsFile))
	require.NoError(t, err)
	assert.NotContains(t, string(sums), "online")
	listing, err := os.ReadFile(filepath.Join(dir, tufrepo.PublicKeyList))
	require.NoError(t, err)
	assert.Equal(t, 5, strings.Count(string(listing), "\n"))

	sealed, err := os.ReadFile(filepath.Join(dir, tufrepo.TargetsKey))
	require.NoError(t, err)
	_, err = tufrepo.Open(sealed, feedtest.PassphraseText)
	require.NoError(t, err)

	_, err = tufrepo.InitKeys(tufrepo.InitOptions{Dir: dir, Passphrase: feedtest.PassphraseText, WorkFactor: tufrepo.MinWorkFactor, Now: start})
	assert.ErrorIs(t, err, tufrepo.ErrNotEmpty)
	_, err = tufrepo.InitKeys(tufrepo.InitOptions{Dir: filepath.Join(t.TempDir(), "x"), Passphrase: "weak", WorkFactor: tufrepo.MinWorkFactor, Now: start})
	assert.ErrorIs(t, err, tufrepo.ErrPassphrase)
}

func TestATestRootIsMarkedAndStillVerifies(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "test")
	_, err := tufrepo.InitKeys(tufrepo.InitOptions{Dir: dir, Passphrase: feedtest.PassphraseText, WorkFactor: tufrepo.MinWorkFactor, Test: true, Now: start})
	require.NoError(t, err)
	root, err := os.ReadFile(filepath.Join(dir, tufrepo.RootFile))
	require.NoError(t, err)
	test, err := updatefeed.IsTestRoot(root)
	require.NoError(t, err)
	assert.True(t, test)
	_, err = updatefeed.New(updatefeed.Options{Root: root, Metadata: tufrepo.DirSource{Dir: dir}})
	require.NoError(t, err)
	_, err = updatefeed.IsTestRoot([]byte("nope"))
	assert.Error(t, err)
}

func TestBuildReleaseRefusesArchivesThatDoNotMatchSHA256SUMS(t *testing.T) {
	feed := feedtest.New(t, start)
	build := func(dist string, version string) error {
		_, err := tufrepo.BuildRelease(tufrepo.BuildInput{
			Version: version, Kind: "patch", Date: start, DistDir: dist,
			Image:   updatefeed.Image{Repository: "ghcr.io/khaymah/dhow", IndexDigest: "sha256:" + strings.Repeat("c", 64)},
			NotesAr: "a", NotesEn: "e", Inputs: tufrepo.Inputs{Security: updatefeed.Security{Severity: "none", Advisories: []string{}}, Runner: []int{1}, Spec: []int{1}},
		})
		return err
	}
	dist := feed.Dist("1.0.0")
	require.NoError(t, build(dist, "1.0.0"))

	require.NoError(t, os.WriteFile(filepath.Join(dist, "dhow-compose_1.0.0.tar.gz"), []byte("tampered"), 0o600))
	assert.ErrorIs(t, build(dist, "1.0.0"), tufrepo.ErrArtifacts)

	dist = feed.Dist("1.0.0")
	sums, err := os.ReadFile(filepath.Join(dist, "SHA256SUMS"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dist, "SHA256SUMS"), append(sums, []byte(strings.Repeat("d", 64)+"  other.tar.gz\n")...), 0o600))
	assert.ErrorIs(t, build(dist, "1.0.0"), tufrepo.ErrArtifacts)

	assert.ErrorIs(t, build(feed.Dist("1.0.0"), "1.0.0-beta.1"), tufrepo.ErrInputs)
	assert.ErrorIs(t, build(t.TempDir(), "1.0.0"), tufrepo.ErrArtifacts)
}

func TestBuildReleaseMarksARCAndTheKindsOfArtifacts(t *testing.T) {
	feed := feedtest.New(t, start)
	rel := feed.Release("1.0.0-rc.1")
	assert.Equal(t, updatefeed.ChannelRC, rel.Channel)
	assert.Equal(t, "releases/1.0.0", rel.NotesPath)
	components := map[string]string{}
	for _, a := range rel.Artifacts {
		components[a.Component] = a.Os + "/" + a.Arch
	}
	assert.Equal(t, map[string]string{"server": "linux/amd64", "runner": "linux/amd64", "cli": "linux/amd64", "compose": "any/any"}, components)
}

func TestTargetsAreCumulativeAndNeverPublishedTwice(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	first := feed.Read("1.targets.json")
	feed.Release("1.1.0")
	second := feed.Read("2.targets.json")
	assert.NotEqual(t, first, second)

	summary, err := tufrepo.Summary(first)
	require.Error(t, err, "a signed file is not a summary input")
	assert.Empty(t, summary)

	unsigned, err := tufrepo.RenewTargets(second, start.Add(24*time.Hour))
	require.NoError(t, err)
	summary, err = tufrepo.Summary(unsigned)
	require.NoError(t, err)
	assert.Contains(t, summary, "targets version 3")
	assert.Contains(t, summary, "v1.0.0/dhow-release.json")
	assert.Contains(t, summary, "v1.1.0/dhow-server_1.1.0_linux_amd64.tar.gz")

	rel := feed.Release("1.2.0")
	body, err := tufrepo.EncodeRelease(rel)
	require.NoError(t, err)
	add, err := tufrepo.ReleaseTargets(rel, body)
	require.NoError(t, err)
	_, err = tufrepo.BuildTargets(feed.Read("3.targets.json"), add, start)
	assert.Error(t, err)

	_, err = tufrepo.RenewTargets(nil, start)
	assert.ErrorIs(t, err, tufrepo.ErrNoMetadata)
}

func TestSignTargetsNeedsTheTargetsKeyOfTheRoot(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	unsigned, err := tufrepo.RenewTargets(feed.Read("1.targets.json"), start)
	require.NoError(t, err)
	_, _, err = tufrepo.SignTargets(unsigned, feed.Snapshot, feed.Root, start)
	assert.Error(t, err)
	_, _, err = tufrepo.SignTargets(unsigned, feed.Targets, feed.Root, start.Add(200*24*time.Hour))
	assert.Error(t, err)
	signed, version, err := tufrepo.SignTargets(unsigned, feed.Targets, feed.Root, start)
	require.NoError(t, err)
	assert.Equal(t, int64(2), version)
	_, _, err = tufrepo.SignTargets(signed, feed.Targets, feed.Root, start)
	assert.ErrorIs(t, err, tufrepo.ErrSigned)
}

func TestSignOnlineWithTheWrongKeyWritesNothing(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	before := listDir(t, feed.Dir)
	stranger, err := tufrepo.GenerateKey()
	require.NoError(t, err)
	_, err = tufrepo.SignOnline(context.Background(), feed.Dir, feed.Root, tufrepo.OnlineKeys{Snapshot: stranger, Timestamp: feed.Timestamp}, start)
	require.Error(t, err)
	assert.Equal(t, before, listDir(t, feed.Dir))
	_, err = tufrepo.SignOnline(context.Background(), feed.Dir, feed.Root, tufrepo.OnlineKeys{Snapshot: feed.Snapshot, Timestamp: stranger}, start)
	require.Error(t, err)
	assert.Equal(t, before, listDir(t, feed.Dir))
}

func TestSignOnlineNeedsSignedTargets(t *testing.T) {
	feed := feedtest.New(t, start)
	_, err := tufrepo.SignOnline(context.Background(), feed.Dir, feed.Root, tufrepo.OnlineKeys{Snapshot: feed.Snapshot, Timestamp: feed.Timestamp}, start)
	assert.ErrorIs(t, err, tufrepo.ErrNoMetadata)
}

func TestSignOnlineRefusesTargetsThatAreNotSignedByTheTargetsKey(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	broken := []byte(strings.Replace(string(feed.Read("1.targets.json")), `"sig": "`, `"sig": "0`, 1))
	feed.Write("1.targets.json", broken)
	_, err := tufrepo.SignOnline(context.Background(), feed.Dir, feed.Root, tufrepo.OnlineKeys{Snapshot: feed.Snapshot, Timestamp: feed.Timestamp}, start)
	require.Error(t, err)
	assert.NoFileExists(t, filepath.Join(feed.Dir, "2.snapshot.json"))
}

func TestResigningEveryWeekKeepsTheFeedValid(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	for week := 1; week <= 3; week++ {
		now := start.Add(time.Duration(week) * 7 * 24 * time.Hour)
		feed.Online(now)
		result, err := tufrepo.Verify(context.Background(), tufrepo.DirSource{Dir: feed.Dir}, feed.Root, now)
		require.NoError(t, err)
		assert.Equal(t, int64(week+1), result.State.SnapshotVersion)
		assert.Equal(t, int64(week+1), result.State.TimestampVersion)
		assert.Equal(t, int64(1), result.State.TargetsVersion)
	}
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}
