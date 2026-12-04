package tufrepo

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"
)

const sha256Name = "sha256"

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

func SignOnline(ctx context.Context, dir string, root []byte, keys OnlineKeys, now time.Time) (OnlineResult, error) {
	now = now.UTC().Truncate(time.Second)
	targetsVersion, err := Latest(dir, "targets")
	if err != nil {
		return OnlineResult{}, err
	}
	if targetsVersion == 0 {
		return OnlineResult{}, fmt.Errorf("%w: no signed targets file to build on", ErrNoMetadata)
	}
	targets, err := ReadMeta(dir, VersionedName(targetsVersion, "targets"))
	if err != nil {
		return OnlineResult{}, err
	}
	snapVersion, err := Latest(dir, "snapshot")
	if err != nil {
		return OnlineResult{}, err
	}
	snapVersion++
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
	tsVersion, err := nextTimestampVersion(dir)
	if err != nil {
		return OnlineResult{}, err
	}
	timestamp := metadata.Timestamp(now.Add(TimestampLifetime))
	timestamp.Signed.Version = tsVersion
	timestamp.Signed.Meta = map[string]*metadata.MetaFiles{"snapshot.json": metaFile(snapVersion, snapshotBytes)}
	if err := signMeta(timestamp, keys.Timestamp); err != nil {
		return OnlineResult{}, err
	}
	timestampBytes, err := encode(timestamp)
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
	return OnlineResult{SnapshotVersion: snapVersion, TimestampVersion: tsVersion, TargetsVersion: targetsVersion, Expires: timestamp.Signed.Expires}, nil
}

func nextTimestampVersion(dir string) (int64, error) {
	data, err := ReadMeta(dir, TimestampFile)
	if err != nil {
		if errors.Is(err, ErrNoMetadata) {
			return 1, nil
		}
		return 0, err
	}
	previous, err := metadata.Timestamp().FromBytes(data)
	if err != nil {
		return 0, fmt.Errorf("read the current timestamp: %w", err)
	}
	return previous.Signed.Version + 1, nil
}
