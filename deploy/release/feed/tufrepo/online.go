package tufrepo

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	sha256Name   = "sha256"
	scanSnapshot = 8
)

var ErrUntrustedPrevious = errors.New("the metadata already on the branch does not verify, nothing was signed")

type OnlineKeys struct {
	Snapshot  ed25519.PrivateKey
	Timestamp ed25519.PrivateKey
}

type OnlineResult struct {
	SnapshotVersion  int64
	TimestampVersion int64
	TargetsVersion   int64
	Expires          time.Time
}

func metaFile(version int64, data []byte) *metadata.MetaFiles {
	sum := sha256.Sum256(data)
	return &metadata.MetaFiles{Version: version, Length: int64(len(data)), Hashes: metadata.Hashes{sha256Name: sum[:]}}
}

func SignTimestamp(key ed25519.PrivateKey, version int64, expires time.Time, snapshotVersion int64, snapshot []byte) ([]byte, error) {
	timestamp := metadata.Timestamp(expires.UTC().Truncate(time.Second))
	timestamp.Signed.Version = version
	timestamp.Signed.Meta = map[string]*metadata.MetaFiles{"snapshot.json": metaFile(snapshotVersion, snapshot)}
	if err := signMeta(timestamp, key); err != nil {
		return nil, err
	}
	return encode(timestamp)
}

type previous struct {
	timestamp int64
	snapshot  int64
	targets   int64
}

func verifiedSnapshot(dir string, chain []*metadata.Metadata[metadata.RootType], version int64, ref *metadata.MetaFiles) (*metadata.Metadata[metadata.SnapshotType], error) {
	data, err := ReadMeta(dir, VersionedName(version, "snapshot"))
	if err != nil {
		return nil, err
	}
	if ref != nil {
		if err := ref.VerifyLengthHashes(data); err != nil {
			return nil, fmt.Errorf("%w: the snapshot does not match the timestamp: %w", ErrUntrustedPrevious, err)
		}
	}
	snap, err := metadata.Snapshot().FromBytes(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUntrustedPrevious, err)
	}
	if !verifiesUnderChain(chain, metadata.SNAPSHOT, snap) || snap.Signed.Version != version {
		return nil, fmt.Errorf("%w: the snapshot %d is not signed by the snapshot key of the root", ErrUntrustedPrevious, version)
	}
	return snap, nil
}

func verifiesUnderChain[T metadata.Roles](chain []*metadata.Metadata[metadata.RootType], role string, meta *metadata.Metadata[T]) bool {
	for _, root := range chain {
		if root.VerifyDelegate(role, meta) == nil {
			return true
		}
	}
	return false
}

func scanSnapshots(dir string, chain []*metadata.Metadata[metadata.RootType]) (int64, int64) {
	versions, err := Versions(dir, "snapshot")
	if err != nil {
		return 0, 0
	}
	for i := len(versions) - 1; i >= 0 && i >= len(versions)-scanSnapshot; i-- {
		snap, err := verifiedSnapshot(dir, chain[len(chain)-1:], versions[i], nil)
		if err != nil {
			continue
		}
		if tm := snap.Signed.Meta["targets.json"]; tm != nil {
			return versions[i], tm.Version
		}
	}
	return 0, 0
}

func readPrevious(dir string, chain []*metadata.Metadata[metadata.RootType]) (previous, error) {
	final := chain[len(chain)-1]
	data, err := ReadMeta(dir, TimestampFile)
	if errors.Is(err, ErrNoMetadata) {
		snap, targets := scanSnapshots(dir, chain)
		return previous{snapshot: snap, targets: targets}, nil
	}
	if err != nil {
		return previous{}, err
	}
	ts, err := metadata.Timestamp().FromBytes(data)
	if err != nil {
		return previous{}, fmt.Errorf("%w: %w", ErrUntrustedPrevious, err)
	}
	if ts.Signed.Version < 1 || ts.Signed.Version >= updatefeed.MaxVersion-1 {
		return previous{}, fmt.Errorf("%w: the timestamp version is out of range", ErrUntrustedPrevious)
	}
	if final.VerifyDelegate(metadata.TIMESTAMP, ts) == nil {
		return previousFromTimestamp(dir, chain, ts)
	}
	for _, earlier := range chain[:len(chain)-1] {
		if earlier.VerifyDelegate(metadata.TIMESTAMP, ts) == nil {
			snap, targets := scanSnapshots(dir, chain)
			return previous{snapshot: snap, targets: targets}, nil
		}
	}
	return previous{}, fmt.Errorf("%w: the timestamp is not signed by any timestamp key of the root chain", ErrUntrustedPrevious)
}

func previousFromTimestamp(dir string, chain []*metadata.Metadata[metadata.RootType], ts *metadata.Metadata[metadata.TimestampType]) (previous, error) {
	ref := ts.Signed.Meta["snapshot.json"]
	if ref == nil || ref.Version < 1 || ref.Version >= updatefeed.MaxVersion-1 {
		return previous{}, fmt.Errorf("%w: the timestamp names no usable snapshot", ErrUntrustedPrevious)
	}
	snap, err := verifiedSnapshot(dir, chain, ref.Version, ref)
	if err != nil {
		return previous{}, err
	}
	out := previous{timestamp: ts.Signed.Version, snapshot: ref.Version}
	if tm := snap.Signed.Meta["targets.json"]; tm != nil {
		out.targets = tm.Version
	}
	return out, nil
}

func SignOnline(ctx context.Context, dir string, root []byte, keys OnlineKeys, now time.Time) (OnlineResult, error) {
	now = now.UTC().Truncate(time.Second)
	chain, err := RootChain(root, dir)
	if err != nil {
		return OnlineResult{}, err
	}
	final := chain[len(chain)-1]
	prev, err := readPrevious(dir, chain)
	if err != nil {
		return OnlineResult{}, err
	}
	targetsVersion, targets, err := latestTargets(dir, []*metadata.Metadata[metadata.RootType]{final})
	if err != nil {
		return OnlineResult{}, err
	}
	if targetsVersion < prev.targets {
		return OnlineResult{}, fmt.Errorf("%w: the newest targets file is older than the one already published", ErrUntrustedPrevious)
	}
	snapVersion := prev.snapshot + 1
	if snapVersion >= updatefeed.MaxVersion-1 {
		return OnlineResult{}, fmt.Errorf("%w: the snapshot version is out of range", ErrUntrustedPrevious)
	}
	snapshot := metadata.Snapshot(now.Add(SnapshotLifetime))
	snapshot.Signed.Version = snapVersion
	snapshot.Signed.Meta = map[string]*metadata.MetaFiles{"targets.json": metaFile(targetsVersion, targets)}
	if err := signMeta(snapshot, keys.Snapshot); err != nil {
		return OnlineResult{}, err
	}
	snapshotBytes, err := encode(snapshot)
	if err != nil {
		return OnlineResult{}, err
	}
	tsVersion := prev.timestamp + 1
	expires := now.Add(TimestampLifetime)
	timestampBytes, err := SignTimestamp(keys.Timestamp, tsVersion, expires, snapVersion, snapshotBytes)
	if err != nil {
		return OnlineResult{}, err
	}
	snapshotName := VersionedName(snapVersion, "snapshot")
	overlay := OverlaySource{Base: DirSource{Dir: dir}, Extra: map[string][]byte{snapshotName: snapshotBytes, TimestampFile: timestampBytes}}
	if _, err := Verify(ctx, overlay, root, now); err != nil {
		return OnlineResult{}, fmt.Errorf("the new metadata does not verify, nothing was written: %w", err)
	}
	if err := WriteFile(dir, snapshotName, snapshotBytes); err != nil {
		return OnlineResult{}, err
	}
	if err := WriteFile(dir, TimestampFile, timestampBytes); err != nil {
		return OnlineResult{}, err
	}
	return OnlineResult{SnapshotVersion: snapVersion, TimestampVersion: tsVersion, TargetsVersion: targetsVersion, Expires: expires}, nil
}

func latestTargets(dir string, chain []*metadata.Metadata[metadata.RootType]) (int64, []byte, error) {
	version, err := Latest(dir, "targets")
	if err != nil {
		return 0, nil, err
	}
	if version == 0 {
		return 0, nil, fmt.Errorf("%w: no signed targets file to build on", ErrNoMetadata)
	}
	data, err := ReadMeta(dir, VersionedName(version, "targets"))
	if err != nil {
		return 0, nil, err
	}
	targets, err := metadata.Targets().FromBytes(data)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %w", ErrUntrustedPrevious, err)
	}
	if !verifiesUnderChain(chain, metadata.TARGETS, targets) || targets.Signed.Version != version {
		return 0, nil, fmt.Errorf("%w: the targets file %d is not signed by the targets key of the root", ErrUntrustedPrevious, version)
	}
	return version, data, nil
}
