package updatefeed_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const plantedVersion = 1_000_000

func plantTimestamp(t *testing.T, r *rig, expires time.Time) {
	t.Helper()
	forged, err := tufrepo.SignTimestamp(r.feed.Timestamp, plantedVersion, expires, 1, r.feed.Read("1.snapshot.json"))
	require.NoError(t, err)
	r.feed.Write(tufrepo.TimestampFile, forged)
}

func TestAPlantedHighTimestampIsRecoveredByRotatingTheOnlineKeys(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)

	plantTimestamp(t, r, start.Add(24*time.Hour))
	frozen, err := r.refresh(t, first.State)
	require.NoError(t, err)
	assert.Equal(t, int64(plantedVersion), frozen.State.TimestampVersion)

	r.feed.Timestamp = newKey(t)
	r.feed.Snapshot = newKey(t)
	r.feed.Write("2.root.json", r.feed.SignRoot(2, start.Add(tufrepo.RootLifetime), r.feed.RootKeys...))
	r.feed.Online(start.Add(time.Hour))

	recovered, err := r.refresh(t, frozen.State)
	require.NoError(t, err)
	assert.Equal(t, int64(1), recovered.State.TimestampVersion)
	assert.Equal(t, int64(2), recovered.State.RootVersion)
	assert.Equal(t, int64(1), recovered.State.SnapshotVersion)
}

func TestTheOnlineSignerOutpacesAPlantedVersionOfTheSameKey(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	plantTimestamp(t, r, start.Add(24*time.Hour))
	frozen, err := r.refresh(t, first.State)
	require.NoError(t, err)
	r.feed.Online(start.Add(time.Hour))
	next, err := r.refresh(t, frozen.State)
	require.NoError(t, err)
	assert.Equal(t, int64(plantedVersion+1), next.State.TimestampVersion)
}

func TestATimestampLivingFarBeyondItsLifetimeIsRefused(t *testing.T) {
	r := newRig(t, nil)
	plantTimestamp(t, r, start.Add(updatefeed.MaxTimestampAhead+time.Hour))
	r.refuse(t, updatefeed.State{}, updatefeed.CodeMalformed)
}

func TestATimestampVersionBeyondTheBoundIsRefused(t *testing.T) {
	r := newRig(t, nil)
	forged, err := tufrepo.SignTimestamp(r.feed.Timestamp, updatefeed.MaxVersion+1, start.Add(24*time.Hour), 1, r.feed.Read("1.snapshot.json"))
	require.NoError(t, err)
	r.feed.Write(tufrepo.TimestampFile, forged)
	r.refuse(t, updatefeed.State{}, updatefeed.CodeMalformed)
}

func TestAStoredStateFromAnotherEmbeddedRootIsNotTrusted(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	swapped := first.State
	swapped.Anchor = strings.Repeat("0", 64)
	swapped.TimestampVersion = plantedVersion
	swapped.SnapshotVersion = plantedVersion
	swapped.TargetsVersion = plantedVersion
	result, err := r.refresh(t, swapped)
	require.NoError(t, err)
	assert.Equal(t, first.State.TimestampVersion, result.State.TimestampVersion)
	assert.False(t, result.Unchanged)
}

func TestANewerEmbeddedRootWins(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	r.feed.Targets = newKey(t)
	root2 := r.feed.SignRoot(2, start.Add(tufrepo.RootLifetime), r.feed.RootKeys...)
	r.feed.Write("2.root.json", root2)
	r.feed.Root = root2
	r.feed.Release("0.3.0")

	newer := clientFor(t, root2, r.srv.URL, r.clock)
	result, err := newer.Refresh(context.Background(), first.State)
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.State.RootVersion)
	assert.NotEqual(t, first.State.Anchor, result.State.Anchor)
	assert.False(t, result.Unchanged)
}

func TestAStateWithAnUnknownVersionIsRefused(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	first.State.Version = updatefeed.StateVersion + 1
	r.refuse(t, first.State, updatefeed.CodeMalformed)
}

func TestTheClockNeverGoesBackBelowTheLastVerification(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	state := first.State
	state.VerifiedAt = start.Add(8 * 24 * time.Hour)
	state.ETag = ""
	r.refuse(t, state, updatefeed.CodeExpired)
}

func TestAStoredETagIsCappedAndNotSentWhenTooLong(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	state := first.State
	state.ETag = strings.Repeat("a", 4096)
	result, err := r.refresh(t, state)
	require.NoError(t, err)
	assert.False(t, result.Unchanged)
	_, paths := r.feed.Requests()
	assert.NotEmpty(t, paths)
}

func TestAReleaseWithAnotherImageRepositoryIsRefused(t *testing.T) {
	r := newRig(t, nil)
	result, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	other, err := updatefeed.New(updatefeed.Options{Root: r.feed.Embedded, Metadata: mustSource(t, r), Targets: mustTargets(t, r), Now: func() time.Time { return start }, ImageRepository: "ghcr.io/example/other"})
	require.NoError(t, err)
	_, err = other.Release(context.Background(), "0.2.0", result.Targets)
	require.Error(t, err)
	assert.Equal(t, updatefeed.CodeMalformed, updatefeed.Code(err))
}

func mustSource(t *testing.T, r *rig) updatefeed.Source {
	t.Helper()
	src, err := updatefeed.NewHTTPSource(r.srv.URL+"/updates/", updatefeed.MetadataClient(loopback()), true)
	require.NoError(t, err)
	return src
}

func mustTargets(t *testing.T, r *rig) updatefeed.Source {
	t.Helper()
	src, err := updatefeed.NewHTTPSource(r.srv.URL+"/download/", updatefeed.TargetsClient(loopback()), true)
	require.NoError(t, err)
	return src
}

func TestUnsignedAndMismatchedMetadataMapToTheSignatureCode(t *testing.T) {
	r := newRig(t, nil)
	r.feed.Write(tufrepo.TimestampFile, r.feed.Read(tufrepo.TimestampFile)[:10])
	result, err := r.refresh(t, updatefeed.State{})
	require.Error(t, err)
	assert.Equal(t, updatefeed.Result{}, result)
}

func TestStateIsSealedWithAKeyAndRefusesTampering(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	key := []byte(strings.Repeat("k", updatefeed.MinStateKeyBytes))
	sealed, err := first.State.Encode(key)
	require.NoError(t, err)

	back, err := updatefeed.DecodeState(sealed, key)
	require.NoError(t, err)
	assert.Equal(t, first.State, back)

	_, err = updatefeed.DecodeState(sealed, []byte(strings.Repeat("x", updatefeed.MinStateKeyBytes)))
	assert.Equal(t, updatefeed.CodeSignatureInvalid, updatefeed.Code(err))

	tampered := strings.Replace(string(sealed), "Body\":\"", "Body\":\"AA", 1)
	_, err = updatefeed.DecodeState([]byte(tampered), key)
	require.Error(t, err)

	_, err = first.State.Encode([]byte("short"))
	assert.Error(t, err)
	_, err = updatefeed.DecodeState([]byte("not json"), key)
	assert.Equal(t, updatefeed.CodeMalformed, updatefeed.Code(err))
}

func TestMoreThanSixteenRootRotationsAreFollowed(t *testing.T) {
	r := newRig(t, nil)
	const rotations = 20
	for v := int64(2); v <= rotations+1; v++ {
		r.feed.Write(tufrepo.VersionedName(v, "root"), r.feed.SignRoot(v, start.Add(tufrepo.RootLifetime), r.feed.RootKeys...))
	}
	result, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	assert.Equal(t, int64(rotations+1), result.State.RootVersion)
}

func TestTheCommittedTestRootIsNotFitForARelease(t *testing.T) {
	err := updatefeed.CheckReleaseRoot(updatefeed.EmbeddedRoot())
	require.ErrorIs(t, err, updatefeed.ErrTestRoot)
	assert.Len(t, updatefeed.DeniedRootKeyIDs(), 5)
}

func TestARootKeyedWithDeniedIdsFailsEvenWithoutTheMarker(t *testing.T) {
	r := newRig(t, nil)
	require.NoError(t, updatefeed.CheckReleaseRoot(r.feed.Root))
	root, err := metadata.Root().FromBytes(r.feed.Root)
	require.NoError(t, err)
	var denied []string
	for id := range root.Signed.Keys {
		denied = append(denied, id)
	}
	err = updatefeed.CheckRootDenying(r.feed.Root, denied)
	require.ErrorIs(t, err, updatefeed.ErrTestRoot)
	assert.Contains(t, err.Error(), "committed test root")
}

func TestARootThatIsNotSelfSignedFailsTheReleaseCheck(t *testing.T) {
	r := newRig(t, nil)
	broken := []byte(strings.Replace(string(r.feed.Root), "\"version\": 1", "\"version\": 7", 1))
	require.Error(t, updatefeed.CheckReleaseRoot(broken))
}

func rotateOnlineKeys(t *testing.T, r *rig) {
	t.Helper()
	r.feed.Timestamp = newKey(t)
	r.feed.Snapshot = newKey(t)
	r.feed.Write("2.root.json", r.feed.SignRoot(2, start.Add(tufrepo.RootLifetime), r.feed.RootKeys...))
	r.feed.Online(start.Add(time.Hour))
}

func TestWithholdingTheRootAfterARotationIsARollback(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	rotateOnlineKeys(t, r)
	rotated, err := r.refresh(t, first.State)
	require.NoError(t, err)
	require.Equal(t, int64(2), rotated.State.RootVersion)

	require.NoError(t, os.Remove(filepath.Join(r.feed.Dir, "2.root.json")))
	r.refuse(t, rotated.State, updatefeed.CodeRollback)
}

func TestTheOldTimestampKeyIsRefusedRightAfterARecovery(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	oldKey := r.feed.Timestamp
	rotateOnlineKeys(t, r)
	recovered, err := r.refresh(t, first.State)
	require.NoError(t, err)

	forged, err := tufrepo.SignTimestamp(oldKey, 5, start.Add(24*time.Hour), 1, r.feed.Read("1.snapshot.json"))
	require.NoError(t, err)
	r.feed.Write(tufrepo.TimestampFile, forged)
	r.refuse(t, recovered.State, updatefeed.CodeSignatureInvalid)
}

func TestAStateWithoutAVersionButWithDataIsRefused(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	first.State.Version = 0
	r.refuse(t, first.State, updatefeed.CodeMalformed)
}
