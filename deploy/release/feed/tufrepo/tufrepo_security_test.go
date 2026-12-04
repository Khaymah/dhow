package tufrepo_test

import (
	"context"
	"crypto/ed25519"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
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

func signOnline(t *testing.T, feed *feedtest.Feed, now time.Time) (tufrepo.OnlineResult, error) {
	t.Helper()
	return tufrepo.SignOnline(context.Background(), feed.Dir, feed.Embedded, tufrepo.OnlineKeys{Snapshot: feed.Snapshot, Timestamp: feed.Timestamp}, now)
}

func TestAnUnsignedHighVersionFileOnTheBranchDoesNotMoveTheNumbering(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	feed.Write("999999.snapshot.json", []byte(`{"signed":{},"signatures":[]}`))
	feed.Write("888.targets.json", []byte(`{"signed":{},"signatures":[]}`))
	_, err := signOnline(t, feed, start.Add(time.Hour))
	require.Error(t, err, "a targets file that is not signed by the targets key stops the signer")
	assert.NoFileExists(t, filepath.Join(feed.Dir, "2.snapshot.json"))

	require.NoError(t, os.Remove(filepath.Join(feed.Dir, "888.targets.json")))
	result, err := signOnline(t, feed, start.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.SnapshotVersion)
	assert.Equal(t, int64(2), result.TimestampVersion)
}

func TestAPlantedTimestampThatDoesNotVerifyStopsTheSigner(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	stranger, err := tufrepo.GenerateKey()
	require.NoError(t, err)
	forged, err := tufrepo.SignTimestamp(stranger, 7_000_000, start.Add(time.Hour), 1, feed.Read("1.snapshot.json"))
	require.NoError(t, err)
	feed.Write(tufrepo.TimestampFile, forged)
	before := listDir(t, feed.Dir)
	_, err = signOnline(t, feed, start.Add(time.Hour))
	require.ErrorIs(t, err, tufrepo.ErrUntrustedPrevious)
	assert.Equal(t, before, listDir(t, feed.Dir))
}

func TestVersionsBeyondTheBoundAreIgnored(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	feed.Write("2147483647.snapshot.json", []byte("{}"))
	feed.Write("99999999999.targets.json", []byte("{}"))
	latest, err := tufrepo.Latest(feed.Dir, "targets")
	require.NoError(t, err)
	assert.Equal(t, int64(1), latest)
	latest, err = tufrepo.Latest(feed.Dir, "snapshot")
	require.NoError(t, err)
	assert.Equal(t, int64(1), latest)
}

func TestTheSignerRefusesToPublishOlderTargetsThanTheLastPublished(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	feed.Release("1.1.0")
	require.NoError(t, os.Remove(filepath.Join(feed.Dir, "2.targets.json")))
	_, err := signOnline(t, feed, start.Add(time.Hour))
	require.ErrorIs(t, err, tufrepo.ErrUntrustedPrevious)
}

func TestSigningAfterAKeyRotationRestartsTheNumbers(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	forged, err := tufrepo.SignTimestamp(feed.Timestamp, 500, start.Add(time.Hour), 1, feed.Read("1.snapshot.json"))
	require.NoError(t, err)
	feed.Write(tufrepo.TimestampFile, forged)
	feed.Timestamp, feed.Snapshot = mustKey(t), mustKey(t)
	feed.Write("2.root.json", feed.SignRoot(2, start.Add(tufrepo.RootLifetime), feed.RootKeys...))
	result, err := signOnline(t, feed, start.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(1), result.TimestampVersion)
	assert.Equal(t, int64(1), result.SnapshotVersion)
	verified, err := tufrepo.Verify(context.Background(), tufrepo.DirSource{Dir: feed.Dir}, feed.Embedded, start.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(2), verified.State.RootVersion)
}

func mustKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	key, err := tufrepo.GenerateKey()
	require.NoError(t, err)
	return key
}

func TestPreviousTargetsThatDoNotVerifyAreRefused(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	good, err := tufrepo.PreviousTargets(feed.Dir, feed.Embedded)
	require.NoError(t, err)
	assert.Equal(t, feed.Read("1.targets.json"), good)

	forged := []byte(strings.Replace(string(feed.Read("1.targets.json")), `"sig": "`, `"sig": "0`, 1))
	feed.Write("1.targets.json", forged)
	_, err = tufrepo.PreviousTargets(feed.Dir, feed.Embedded)
	require.ErrorIs(t, err, tufrepo.ErrUntrustedPrevious)

	none, err := tufrepo.PreviousTargets(t.TempDir(), feed.Embedded)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestTheTargetsMustExtendTheVerifiedPreviousOnes(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	previous := feed.Read("1.targets.json")

	added, err := tufrepo.CheckAppendOnly(previous, mustRenew(t, previous))
	require.NoError(t, err)
	assert.Empty(t, added)

	feed.Release("1.1.0")
	grown := mustRenew(t, feed.Read("2.targets.json"))
	_, err = tufrepo.CheckAppendOnly(previous, grown)
	require.ErrorIs(t, err, tufrepo.ErrAppendOnly, "the version must be the previous one plus one")

	rel := feed.Release("1.2.0")
	body, err := tufrepo.EncodeRelease(rel)
	require.NoError(t, err)
	add, err := tufrepo.ReleaseTargets(rel, body)
	require.NoError(t, err)
	next, err := tufrepo.BuildTargets(feed.Read("3.targets.json"), add, start)
	require.Error(t, err, "a published release is never added again")
	assert.Nil(t, next)

	smaller, err := tufrepo.BuildTargets(previous, nil, start)
	require.NoError(t, err)
	parsed, err := metadata.Targets().FromBytes(smaller)
	require.NoError(t, err)
	for path := range parsed.Signed.Targets {
		delete(parsed.Signed.Targets, path)
		break
	}
	trimmed, err := parsed.ToBytes(false)
	require.NoError(t, err)
	_, err = tufrepo.CheckAppendOnly(previous, trimmed)
	require.ErrorIs(t, err, tufrepo.ErrAppendOnly, "a removed entry is refused")

	for path := range parsed.Signed.Targets {
		parsed.Signed.Targets[path].Length++
		break
	}
	changed, err := parsed.ToBytes(false)
	require.NoError(t, err)
	_, err = tufrepo.CheckAppendOnly(previous, changed)
	require.ErrorIs(t, err, tufrepo.ErrAppendOnly, "a changed entry is refused")
}

func mustRenew(t *testing.T, previous []byte) []byte {
	t.Helper()
	unsigned, err := tufrepo.RenewTargets(previous, start)
	require.NoError(t, err)
	return unsigned
}

func TestTheSigningSummaryListsWhatIsAddedAndShowsTheRelease(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	previous := feed.Read("1.targets.json")
	rel := feed.Release("1.1.0")
	body := feed.Asset("v1.1.0/dhow-release.json")
	add, err := tufrepo.ReleaseTargets(rel, body)
	require.NoError(t, err)
	unsigned, err := tufrepo.BuildTargets(previous, add, start)
	require.NoError(t, err)

	summary, err := tufrepo.Summary(unsigned, previous)
	require.NoError(t, err)
	assert.Contains(t, summary, "added: 5 entries")
	assert.Contains(t, summary, "v1.1.0/dhow-release.json")
	assert.NotContains(t, summary, "v1.0.0/")

	decoded, text, err := tufrepo.CheckRelease(body, unsigned)
	require.NoError(t, err)
	assert.Equal(t, "1.1.0", decoded.Version)
	assert.Contains(t, text, "image ghcr.io/khaymah/dhow@sha256:")
	assert.Contains(t, text, "artifact server linux/amd64")

	other := strings.Replace(string(body), "ghcr.io/khaymah/dhow", "ghcr.io/example/other", 1)
	_, _, err = tufrepo.CheckRelease([]byte(other), unsigned)
	require.ErrorIs(t, err, tufrepo.ErrAppendOnly, "a release file that is not the one in the targets is refused")
}

func TestTheTargetsFileSizeIsCheckedAgainstTheClientLimit(t *testing.T) {
	assert.Empty(t, tufrepo.TargetsSizeWarning(make([]byte, 1024)))
	assert.NotEmpty(t, tufrepo.TargetsSizeWarning(make([]byte, updatefeed.MaxTargetsBytes*8/10)))

	add := map[string]*metadata.TargetFiles{}
	for i := range 6000 {
		path := "v1.0." + strings.Repeat("9", 1) + "/" + strings.Repeat("a", 200) + string(rune('a'+i%26)) + strings.Repeat("b", i%50) + "-" + strconv.Itoa(i)
		add[path] = &metadata.TargetFiles{Length: 1, Hashes: metadata.Hashes{"sha256": []byte(strings.Repeat("x", 32))}}
	}
	_, err := tufrepo.BuildTargets(nil, add, start)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "client reads at most")
}

func TestTheSiteKeepsOnlyTheVerifiedReferencedVersions(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	feed.Write("77.snapshot.json", []byte("{}"))
	feed.Write("88.targets.json", []byte("{}"))
	docs := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(docs, "index.html"), []byte("docs"), 0o600))
	out := filepath.Join(t.TempDir(), "site")
	report, err := tufrepo.Assemble(context.Background(), tufrepo.SiteOptions{Docs: docs, Meta: feed.Dir, Out: out, Root: feed.Embedded, Now: start})
	require.NoError(t, err)
	assert.Equal(t, []string{"1.root.json", "1.snapshot.json", "1.targets.json", "timestamp.json"}, report.MetaFiles)
	assert.False(t, report.MetaExpired)

	late := start.Add(30 * 24 * time.Hour)
	expired, err := tufrepo.Assemble(context.Background(), tufrepo.SiteOptions{Docs: docs, Meta: feed.Dir, Out: filepath.Join(t.TempDir(), "late"), Root: feed.Embedded, Now: late})
	require.NoError(t, err)
	assert.True(t, expired.MetaExpired)
	assert.Equal(t, report.MetaFiles, expired.MetaFiles)
}

func loopback() updatefeed.NetworkOptions {
	return updatefeed.NetworkOptions{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, AllowHTTP: true}
}

func TestTheLiveCheckComparesThePagesCopyWithTheBranch(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	srv := feed.Serve()
	source, err := updatefeed.NewHTTPSource(srv.URL+feedtest.MetadataPrefix, updatefeed.MetadataClient(loopback()), true)
	require.NoError(t, err)

	issue, err := tufrepo.CheckLive(context.Background(), source, feed.Dir, feed.Embedded, start)
	require.NoError(t, err)
	assert.Nil(t, issue)

	ahead := t.TempDir()
	require.NoError(t, os.CopyFS(ahead, os.DirFS(feed.Dir)))
	_, err = tufrepo.SignOnline(context.Background(), ahead, feed.Embedded, tufrepo.OnlineKeys{Snapshot: feed.Snapshot, Timestamp: feed.Timestamp}, start.Add(time.Hour))
	require.NoError(t, err)
	issue, err = tufrepo.CheckLive(context.Background(), source, ahead, feed.Embedded, start.Add(time.Hour))
	require.NoError(t, err)
	require.NotNil(t, issue)
	assert.Contains(t, issue.Body, "the live site serves timestamp 1")

	issue, err = tufrepo.CheckLive(context.Background(), source, feed.Dir, feed.Embedded, start.Add(30*24*time.Hour))
	require.Error(t, err, "the branch itself is expired")
	assert.Nil(t, issue)

	missing, err := updatefeed.NewHTTPSource(srv.URL+"/nowhere/", updatefeed.MetadataClient(loopback()), true)
	require.NoError(t, err)
	issue, err = tufrepo.CheckLive(context.Background(), missing, feed.Dir, feed.Embedded, start)
	require.NoError(t, err)
	require.NotNil(t, issue)
	assert.Contains(t, issue.Body, "does not verify")
}

func TestSigningContinuesAfterASnapshotOnlyRotation(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	feed.Snapshot = mustKey(t)
	feed.Write("2.root.json", feed.SignRoot(2, start.Add(tufrepo.RootLifetime), feed.RootKeys...))
	result, err := signOnline(t, feed, start.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.TimestampVersion)
	verified, err := tufrepo.Verify(context.Background(), tufrepo.DirSource{Dir: feed.Dir}, feed.Embedded, start.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(2), verified.State.RootVersion)
}

func TestRenewingContinuesAfterATargetsKeyRotation(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	feed.Targets = mustKey(t)
	root2 := feed.SignRoot(2, start.Add(tufrepo.RootLifetime), feed.RootKeys...)
	feed.Write("2.root.json", root2)

	previous, err := tufrepo.PreviousTargets(feed.Dir, feed.Embedded)
	require.NoError(t, err)
	assert.Equal(t, feed.Read("1.targets.json"), previous)
	final, err := tufrepo.FinalRoot(feed.Embedded, feed.Dir)
	require.NoError(t, err)
	assert.Equal(t, root2, final)

	unsigned, err := tufrepo.RenewTargets(previous, start.Add(time.Hour))
	require.NoError(t, err)
	signed, version, err := tufrepo.SignTargets(unsigned, feed.Targets, final, start.Add(time.Hour))
	require.NoError(t, err)
	feed.Write(tufrepo.VersionedName(version, "targets"), signed)
	_, err = signOnline(t, feed, start.Add(time.Hour))
	require.NoError(t, err)
	verified, err := tufrepo.Verify(context.Background(), tufrepo.DirSource{Dir: feed.Dir}, feed.Embedded, start.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(2), verified.State.TargetsVersion)
}

func TestTheSignerRefusesTargetsStillSignedByTheOldTargetsKey(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	feed.Targets = mustKey(t)
	feed.Write("2.root.json", feed.SignRoot(2, start.Add(tufrepo.RootLifetime), feed.RootKeys...))
	_, err := signOnline(t, feed, start.Add(time.Hour))
	require.ErrorIs(t, err, tufrepo.ErrUntrustedPrevious)
}

func TestImagesRefusesAForeignRepository(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	sums := t.TempDir()
	foreign := strings.Replace(string(feed.Asset("v1.0.0/dhow-release.json")), "ghcr.io/khaymah/dhow", "ghcr.io/example/other", 1)
	require.NoError(t, os.MkdirAll(filepath.Join(sums, "v1.0.0"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sums, "v1.0.0", "dhow-release.json"), []byte(foreign), 0o600))
	_, err := tufrepo.Images(context.Background(), feed.Dir, sums, feed.Embedded, start)
	require.Error(t, err)
}

func TestSHA256SUMSEntriesMissingFromTheTargetsAreReported(t *testing.T) {
	targets := map[string]updatefeed.Target{"v1.0.0/dhow-release.json": {Sha256: "x"}}
	sums := map[string]map[string]string{"v1.0.0": {"extra_1.0.0.tar.gz": strings.Repeat("a", 64)}}
	problems := tufrepo.Compare(targets, sums, map[string][]byte{"v1.0.0": []byte("x")})
	assert.Contains(t, strings.Join(problems, ";"), "extra_1.0.0.tar.gz is in the signed SHA256SUMS but not in the signed targets")
}

func TestRotatingTheOnlineKeysEndToEnd(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	clock := start
	client, err := updatefeed.New(updatefeed.Options{Root: feed.Embedded, Metadata: tufrepo.DirSource{Dir: feed.Dir}, Now: func() time.Time { return clock }})
	require.NoError(t, err)
	first, err := client.Refresh(context.Background(), updatefeed.State{})
	require.NoError(t, err)

	forged, err := tufrepo.SignTimestamp(feed.Timestamp, 999_999, start.Add(24*time.Hour), 1, feed.Read("1.snapshot.json"))
	require.NoError(t, err)
	feed.Write(tufrepo.TimestampFile, forged)
	frozen, err := client.Refresh(context.Background(), first.State)
	require.NoError(t, err)
	require.Equal(t, int64(999_999), frozen.State.TimestampVersion)

	out := t.TempDir()
	keyPath := filepath.Join(t.TempDir(), "online", "timestamp.key")
	result, err := tufrepo.RotateRootKeys(tufrepo.RotateOptions{
		CurrentRoot: feed.Root, OldKeys: feed.RootKeys[:1], Out: filepath.Join(out, "signed"), Now: start, NewTimestampKey: keyPath,
	})
	require.NoError(t, err)
	assert.Contains(t, result.Files, keyPath)
	seed, err := os.ReadFile(keyPath)
	require.NoError(t, err)
	feed.Timestamp, err = tufrepo.ParseSeed(string(seed))
	require.NoError(t, err)
	next, err := os.ReadFile(filepath.Join(out, "signed", "2.root.json"))
	require.NoError(t, err)
	feed.Write("2.root.json", next)

	clock = start.Add(time.Hour)
	feed.Online(clock)
	recovered, err := client.Refresh(context.Background(), frozen.State)
	require.NoError(t, err)
	assert.Equal(t, int64(1), recovered.State.TimestampVersion)
	assert.Equal(t, int64(2), recovered.State.RootVersion)
}

func TestRotatingTheTargetsKeySealsItAndNeedsAPassphrase(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	keyPath := filepath.Join(t.TempDir(), "targets.key.age")
	_, err := tufrepo.RotateRootKeys(tufrepo.RotateOptions{
		CurrentRoot: feed.Root, OldKeys: feed.RootKeys[:1], Out: t.TempDir(), Now: start, NewTargetsKey: keyPath, TargetsPassphrase: "weak", WorkFactor: tufrepo.MinWorkFactor,
	})
	require.ErrorIs(t, err, tufrepo.ErrPassphrase)
	_, err = tufrepo.RotateRootKeys(tufrepo.RotateOptions{
		CurrentRoot: feed.Root, OldKeys: feed.RootKeys[:1], Out: t.TempDir(), Now: start, NewTargetsKey: keyPath, TargetsPassphrase: feedtest.Passphrase(9), WorkFactor: tufrepo.MinWorkFactor,
	})
	require.NoError(t, err)
	sealed, err := os.ReadFile(keyPath)
	require.NoError(t, err)
	_, err = tufrepo.Open(sealed, feedtest.Passphrase(9))
	require.NoError(t, err)
}

func TestRotatingToASingleRootKeyIsRefusedForARealRoot(t *testing.T) {
	dir, roots, _, err := ceremony(t, false, 2)
	require.NoError(t, err)
	rootJSON, err := os.ReadFile(filepath.Join(dir, tufrepo.RootFile))
	require.NoError(t, err)
	sealed, err := os.ReadFile(filepath.Join(roots[0], tufrepo.RootKeyFile(1)))
	require.NoError(t, err)
	k1, err := tufrepo.Open(sealed, feedtest.Passphrase(1))
	require.NoError(t, err)
	sealed, err = os.ReadFile(filepath.Join(roots[1], tufrepo.RootKeyFile(2)))
	require.NoError(t, err)
	k2, err := tufrepo.Open(sealed, feedtest.Passphrase(2))
	require.NoError(t, err)
	base := t.TempDir()
	_, err = tufrepo.RotateRootKeys(tufrepo.RotateOptions{
		CurrentRoot: rootJSON, OldKeys: []ed25519.PrivateKey{k1, k2}, NewDirs: []string{filepath.Join(base, "n")}, NewPassphrases: []string{feedtest.Passphrase(5)},
		Threshold: 1, WorkFactor: tufrepo.MinWorkFactor, Out: filepath.Join(base, "out"), Now: start,
	})
	require.ErrorIs(t, err, tufrepo.ErrCeremony)
}

func TestKeyDirectoriesThatAreAliasesOfEachOtherAreRefused(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "stick")
	require.NoError(t, os.MkdirAll(real, 0o755))
	alias := filepath.Join(base, "alias")
	require.NoError(t, os.Symlink(real, alias))
	_, err := tufrepo.InitKeys(tufrepo.InitOptions{
		Dir: filepath.Join(base, "usb"), RootDirs: []string{real, alias, filepath.Join(base, "c")},
		RootPassphrases:   []string{feedtest.Passphrase(1), feedtest.Passphrase(2), feedtest.Passphrase(3)},
		TargetsPassphrase: feedtest.Passphrase(4), Threshold: 2, WorkFactor: tufrepo.MinWorkFactor, Now: start,
	})
	require.ErrorIs(t, err, tufrepo.ErrCeremony)
	_, err = tufrepo.InitKeys(tufrepo.InitOptions{
		Dir: filepath.Join(base, "stick", "..", "stick", "sub"), RootDirs: []string{real, filepath.Join(base, "b"), filepath.Join(base, "c")},
		RootPassphrases:   []string{feedtest.Passphrase(1), feedtest.Passphrase(2), feedtest.Passphrase(3)},
		TargetsPassphrase: feedtest.Passphrase(4), Threshold: 2, WorkFactor: tufrepo.MinWorkFactor, Now: start,
	})
	require.NoError(t, err)
}

func TestPassphrasesMustComeFromTheWordList(t *testing.T) {
	assert.ErrorIs(t, tufrepo.CheckPassphrase("alpha bravo charlie delta echo foxtrot golf hotel"), tufrepo.ErrPassphrase)
	generated, err := tufrepo.GeneratePassphrase(10)
	require.NoError(t, err)
	assert.NoError(t, tufrepo.CheckPassphrase(generated))
	assert.Len(t, tufrepo.Words(), 2048)
}

func TestTheBaseMustMatchThePublishedFeed(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	srv := feed.Serve()
	source, err := updatefeed.NewHTTPSource(srv.URL+feedtest.MetadataPrefix, updatefeed.MetadataClient(loopback()), true)
	require.NoError(t, err)
	current := feed.Read("1.targets.json")
	require.NoError(t, tufrepo.CheckBase(context.Background(), source, current, feed.Embedded, start))
	require.ErrorIs(t, tufrepo.CheckBase(context.Background(), source, nil, feed.Embedded, start), tufrepo.ErrAppendOnly)

	empty, err := updatefeed.NewHTTPSource(srv.URL+"/nowhere/", updatefeed.MetadataClient(loopback()), true)
	require.NoError(t, err)
	require.NoError(t, tufrepo.CheckBase(context.Background(), empty, nil, feed.Embedded, start))
	require.ErrorIs(t, tufrepo.CheckBase(context.Background(), empty, current, feed.Embedded, start), tufrepo.ErrAppendOnly)
}
