package tufrepo_test

import (
	"context"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo/feedtest"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

var start = time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)

func TestPassphraseNeedsSevenWords(t *testing.T) {
	assert.ErrorIs(t, tufrepo.CheckPassphrase("one two three four five six"), tufrepo.ErrPassphrase)
	assert.ErrorIs(t, tufrepo.CheckPassphrase(""), tufrepo.ErrPassphrase)
	assert.ErrorIs(t, tufrepo.CheckPassphrase("same Same same SAME same same same same"), tufrepo.ErrPassphrase)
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
	_, err = tufrepo.Seal(key, feedtest.PassphraseText, tufrepo.MaxWorkFactor+1)
	assert.Error(t, err)
}

func TestSeedsAreParsedStrictly(t *testing.T) {
	for _, bad := range []string{"", "zz", strings.Repeat("a", 63), strings.Repeat("a", 66)} {
		_, err := tufrepo.ParseSeed(bad)
		assert.ErrorIs(t, err, tufrepo.ErrKeyFile, bad)
	}
}

func ceremony(t *testing.T, test bool, threshold int) (string, []string, tufrepo.InitResult, error) {
	t.Helper()
	base := t.TempDir()
	roots := []string{filepath.Join(base, "stick-a"), filepath.Join(base, "stick-b"), filepath.Join(base, "stick-c")}
	result, err := tufrepo.InitKeys(tufrepo.InitOptions{
		Dir: filepath.Join(base, "usb"), RootDirs: roots,
		RootPassphrases:   []string{feedtest.Passphrase(1), feedtest.Passphrase(2), feedtest.Passphrase(3)},
		TargetsPassphrase: feedtest.Passphrase(4), Threshold: threshold, WorkFactor: tufrepo.MinWorkFactor, Test: test, Now: start,
	})
	return filepath.Join(base, "usb"), roots, result, err
}

func TestInitKeysWritesAThresholdCeremonyThatVerifies(t *testing.T) {
	dir, roots, result, err := ceremony(t, false, 2)
	require.NoError(t, err)
	for _, name := range result.Files {
		info, err := os.Stat(name)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), name)
	}
	for i, stick := range roots {
		entries, err := os.ReadDir(stick)
		require.NoError(t, err)
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		assert.Equal(t, []string{"1.root.json", "SHA256SUMS", tufrepo.RootKeyFile(i + 1)}, names)
	}
	rootJSON, err := os.ReadFile(filepath.Join(dir, tufrepo.RootFile))
	require.NoError(t, err)
	require.NoError(t, updatefeed.CheckReleaseRoot(rootJSON))
	parsed, err := metadata.Root().FromBytes(rootJSON)
	require.NoError(t, err)
	assert.Equal(t, 2, parsed.Signed.Roles[metadata.ROOT].Threshold)
	assert.Len(t, parsed.Signed.Roles[metadata.ROOT].KeyIDs, 3)
	assert.Len(t, parsed.Signatures, 3)
	sums, err := os.ReadFile(filepath.Join(dir, tufrepo.SumsFile))
	require.NoError(t, err)
	assert.NotContains(t, string(sums), "online")
	listing, err := os.ReadFile(filepath.Join(dir, tufrepo.PublicKeyList))
	require.NoError(t, err)
	assert.Equal(t, 6, strings.Count(string(listing), "\n"))

	sealed, err := os.ReadFile(filepath.Join(dir, tufrepo.TargetsKey))
	require.NoError(t, err)
	_, err = tufrepo.Open(sealed, feedtest.Passphrase(4))
	require.NoError(t, err)
	_, err = tufrepo.Open(sealed, feedtest.Passphrase(1))
	assert.ErrorIs(t, err, tufrepo.ErrKeyFile)
}

func TestTheCeremonyRefusesWeakSharedOrSingleKeySettings(t *testing.T) {
	base := t.TempDir()
	sticks := []string{filepath.Join(base, "a"), filepath.Join(base, "b"), filepath.Join(base, "c")}
	options := func() tufrepo.InitOptions {
		return tufrepo.InitOptions{
			Dir: filepath.Join(base, "usb"), RootDirs: sticks,
			RootPassphrases:   []string{feedtest.Passphrase(1), feedtest.Passphrase(2), feedtest.Passphrase(3)},
			TargetsPassphrase: feedtest.Passphrase(4), Threshold: 2, WorkFactor: tufrepo.MinWorkFactor, Now: start,
		}
	}
	cases := map[string]func(*tufrepo.InitOptions){
		"threshold one for a real root": func(o *tufrepo.InitOptions) { o.Threshold = 1 },
		"threshold above the keys":      func(o *tufrepo.InitOptions) { o.Threshold = 4 },
		"one passphrase for two keys":   func(o *tufrepo.InitOptions) { o.RootPassphrases[1] = o.RootPassphrases[0] },
		"the targets reuses a root key": func(o *tufrepo.InitOptions) { o.TargetsPassphrase = o.RootPassphrases[2] },
		"two keys in one directory":     func(o *tufrepo.InitOptions) { o.RootDirs = []string{sticks[0], sticks[0], sticks[2]} },
		"a root key beside the targets": func(o *tufrepo.InitOptions) { o.RootDirs = []string{o.Dir, sticks[1], sticks[2]} },
		"a missing passphrase":          func(o *tufrepo.InitOptions) { o.RootPassphrases = o.RootPassphrases[:2] },
		"a weak passphrase":             func(o *tufrepo.InitOptions) { o.RootPassphrases[0] = "weak" },
		"a repeated word passphrase":    func(o *tufrepo.InitOptions) { o.TargetsPassphrase = strings.Repeat("same ", 9) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			o := options()
			o.RootDirs = append([]string(nil), sticks...)
			o.RootPassphrases = append([]string(nil), o.RootPassphrases...)
			change(&o)
			_, err := tufrepo.InitKeys(o)
			require.Error(t, err)
			assert.NoDirExists(t, filepath.Join(base, "usb"))
		})
	}
	o := options()
	_, err := tufrepo.InitKeys(o)
	require.NoError(t, err)
	_, err = tufrepo.InitKeys(o)
	assert.ErrorIs(t, err, tufrepo.ErrNotEmpty)
}

func TestATestRootIsMarkedAndStillVerifies(t *testing.T) {
	dir, _, _, err := ceremony(t, true, 1)
	require.NoError(t, err)
	root, err := os.ReadFile(filepath.Join(dir, tufrepo.RootFile))
	require.NoError(t, err)
	test, err := updatefeed.IsTestRoot(root)
	require.NoError(t, err)
	assert.True(t, test)
	require.ErrorIs(t, updatefeed.CheckReleaseRoot(root), updatefeed.ErrTestRoot)
	_, err = updatefeed.New(updatefeed.Options{Root: root, Metadata: tufrepo.DirSource{Dir: dir}})
	require.NoError(t, err)
	_, err = updatefeed.IsTestRoot([]byte("nope"))
	assert.Error(t, err)
}

func TestARootChangeNeedsTheThresholdOfTheCurrentKeys(t *testing.T) {
	dir, roots, _, err := ceremony(t, false, 2)
	require.NoError(t, err)
	rootJSON, err := os.ReadFile(filepath.Join(dir, tufrepo.RootFile))
	require.NoError(t, err)
	open := func(i int) ed25519.PrivateKey {
		sealed, err := os.ReadFile(filepath.Join(roots[i], tufrepo.RootKeyFile(i+1)))
		require.NoError(t, err)
		key, err := tufrepo.Open(sealed, feedtest.Passphrase(i+1))
		require.NoError(t, err)
		return key
	}
	base := t.TempDir()
	_, err = tufrepo.RotateRootKeys(tufrepo.RotateOptions{CurrentRoot: rootJSON, OldKeys: []ed25519.PrivateKey{open(0)}, Out: filepath.Join(base, "out"), Now: start})
	require.Error(t, err, "one of three root keys cannot change the root")
	assert.NoDirExists(t, filepath.Join(base, "out"))

	result, err := tufrepo.RotateRootKeys(tufrepo.RotateOptions{
		CurrentRoot: rootJSON, OldKeys: []ed25519.PrivateKey{open(0), open(2)},
		NewDirs:        []string{filepath.Join(base, "n1"), filepath.Join(base, "n2"), filepath.Join(base, "n3")},
		NewPassphrases: []string{feedtest.Passphrase(5), feedtest.Passphrase(6), feedtest.Passphrase(7)},
		Threshold:      2, WorkFactor: tufrepo.MinWorkFactor, Out: filepath.Join(base, "out"), Now: start.Add(time.Hour),
	})
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.Version)
	next, err := os.ReadFile(filepath.Join(base, "out", "2.root.json"))
	require.NoError(t, err)
	parsed, err := metadata.Root().FromBytes(next)
	require.NoError(t, err)
	assert.Len(t, parsed.Signatures, 5, "two old keys and three new keys sign")

	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	_, err = tufrepo.RootChain(rootJSON, feed.Dir)
	require.NoError(t, err)
	require.NoError(t, tufrepo.WriteFile(feed.Dir, "1.root.json", rootJSON))
	require.NoError(t, tufrepo.WriteFile(feed.Dir, "2.root.json", next))
	chain, err := tufrepo.RootChain(rootJSON, feed.Dir)
	require.NoError(t, err)
	assert.Len(t, chain, 2)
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

	summary, err := tufrepo.Summary(first, nil)
	require.Error(t, err, "a signed file is not a summary input")
	assert.Empty(t, summary)

	unsigned, err := tufrepo.RenewTargets(second, start.Add(24*time.Hour))
	require.NoError(t, err)
	summary, err = tufrepo.Summary(unsigned, second)
	require.NoError(t, err)
	assert.Contains(t, summary, "targets version 3")
	assert.Contains(t, summary, "added: 0 entries")
	assert.Contains(t, summary, "unchanged from the verified previous targets: 10 entries")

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
