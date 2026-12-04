package updatefeed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"
	"github.com/theupdateframework/go-tuf/v2/metadata/trustedmetadata"
)

const (
	MaxRootBytes       = 64 << 10
	MaxTimestampBytes  = 16 << 10
	MaxSnapshotBytes   = 64 << 10
	MaxTargetsBytes    = 1 << 20
	MaxRootRotations   = 16
	MaxClockSkew       = 5 * time.Minute
	ReleaseTargetName  = "dhow-release.json"
	snapshotFile       = "snapshot.json"
	targetsFile        = "targets.json"
	timestampFile      = "timestamp.json"
	sha256Algorithm    = "sha256"
	releasePathPattern = "v%s/" + ReleaseTargetName
)

type State struct {
	Root             []byte
	RootVersion      int64
	TimestampVersion int64
	SnapshotVersion  int64
	TargetsVersion   int64
	TimestampExpires time.Time
	ETag             string
	VerifiedAt       time.Time
}

type Target struct {
	Length int64
	Sha256 string
}

type Result struct {
	State       State
	Unchanged   bool
	Targets     map[string]Target
	ClockSkew   time.Duration
	ClockSkewed bool
}

type Options struct {
	Root     []byte
	Metadata Source
	Targets  Source
	Now      func() time.Time
}

type Client struct {
	root     []byte
	metadata Source
	targets  Source
	now      func() time.Time
}

func New(o Options) (*Client, error) {
	root := o.Root
	if len(root) == 0 {
		root = embeddedRoot
	}
	if _, err := parseRoot(root); err != nil {
		return nil, err
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	if o.Metadata == nil {
		return nil, fmt.Errorf("%w: the client needs a metadata source", ErrMalformed)
	}
	return &Client{root: root, metadata: o.Metadata, targets: o.Targets, now: now}, nil
}

type session struct {
	client  *Client
	state   State
	now     time.Time
	trusted *trustedmetadata.TrustedMetadata
	root    []byte
}

func (c *Client) Refresh(ctx context.Context, state State) (Result, error) {
	now := c.now().UTC()
	root := c.root
	if len(state.Root) > 0 {
		root = state.Root
	}
	trusted, err := trustedmetadata.New(root)
	if err != nil {
		return Result{}, mapTUF(err)
	}
	if len(state.Root) > 0 && trusted.Root.Signed.Version < state.RootVersion {
		return Result{}, fmt.Errorf("%w: the stored root is older than the one that was trusted", ErrRollback)
	}
	trusted.RefTime = now
	s := &session{client: c, state: state, now: now, trusted: trusted, root: root}
	if err := s.advanceRoot(ctx); err != nil {
		return Result{}, err
	}
	doc, unchanged, err := s.timestamp(ctx)
	if err != nil || unchanged {
		return s.unchanged(unchanged), err
	}
	if err := s.snapshot(ctx); err != nil {
		return Result{}, err
	}
	targets, err := s.targets(ctx)
	if err != nil {
		return Result{}, err
	}
	result := s.result(targets, doc)
	return result, nil
}

func (s *session) unchanged(unchanged bool) Result {
	if !unchanged {
		return Result{}
	}
	return Result{State: s.state, Unchanged: true}
}

func (s *session) advanceRoot(ctx context.Context) error {
	for range MaxRootRotations {
		next := s.trusted.Root.Signed.Version + 1
		doc, err := s.client.metadata.Fetch(ctx, fmt.Sprintf("%d.root.json", next), MaxRootBytes, "")
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := s.trusted.UpdateRoot(doc.Body); err != nil {
			return mapTUF(err)
		}
		s.root = doc.Body
	}
	return fmt.Errorf("%w: more than %d root changes in a row", ErrMalformed, MaxRootRotations)
}

func (s *session) timestamp(ctx context.Context) (Document, bool, error) {
	etag := ""
	if s.state.TimestampVersion > 0 && s.trusted.Root.Signed.Version == s.state.RootVersion {
		etag = s.state.ETag
	}
	doc, err := s.client.metadata.Fetch(ctx, timestampFile, MaxTimestampBytes, etag)
	if err != nil {
		return Document{}, false, notFoundIsUnreachable(err)
	}
	if doc.NotModified {
		if s.now.After(s.state.TimestampExpires) {
			return doc, false, fmt.Errorf("%w: the trusted timestamp has run out", ErrExpired)
		}
		return doc, true, nil
	}
	ts, err := s.trusted.UpdateTimestamp(doc.Body)
	if err != nil {
		return doc, false, mapTUF(err)
	}
	if ts.Signed.Version < s.state.TimestampVersion || ts.Signed.Expires.Before(s.state.TimestampExpires) {
		return doc, false, fmt.Errorf("%w: the timestamp is older than the last one seen", ErrRollback)
	}
	if meta := ts.Signed.Meta[snapshotFile]; meta == nil || meta.Version < s.state.SnapshotVersion {
		return doc, false, fmt.Errorf("%w: the snapshot is older than the last one seen", ErrRollback)
	}
	return doc, false, nil
}

func (s *session) snapshot(ctx context.Context) error {
	meta := s.trusted.Timestamp.Signed.Meta[snapshotFile]
	if err := requireDigest(meta); err != nil {
		return err
	}
	doc, err := s.client.metadata.Fetch(ctx, fmt.Sprintf("%d.snapshot.json", meta.Version), min(meta.Length, MaxSnapshotBytes), "")
	if err != nil {
		return notFoundIsUnreachable(err)
	}
	snap, err := s.trusted.UpdateSnapshot(doc.Body, false)
	if err != nil {
		return mapTUF(err)
	}
	if tm := snap.Signed.Meta[targetsFile]; tm == nil || tm.Version < s.state.TargetsVersion {
		return fmt.Errorf("%w: the targets are older than the last ones seen", ErrRollback)
	}
	return nil
}

func (s *session) targets(ctx context.Context) (map[string]Target, error) {
	meta := s.trusted.Snapshot.Signed.Meta[targetsFile]
	if err := requireDigest(meta); err != nil {
		return nil, err
	}
	doc, err := s.client.metadata.Fetch(ctx, fmt.Sprintf("%d.targets.json", meta.Version), min(meta.Length, MaxTargetsBytes), "")
	if err != nil {
		return nil, notFoundIsUnreachable(err)
	}
	targets, err := s.trusted.UpdateTargets(doc.Body)
	if err != nil {
		return nil, mapTUF(err)
	}
	out := make(map[string]Target, len(targets.Signed.Targets))
	for path, file := range targets.Signed.Targets {
		sum, ok := file.Hashes[sha256Algorithm]
		if !ok || file.Length < 1 {
			return nil, fmt.Errorf("%w: the target %q has no sha256 or length", ErrMalformed, path)
		}
		out[path] = Target{Length: file.Length, Sha256: hex.EncodeToString(sum)}
	}
	return out, nil
}

func (s *session) result(targets map[string]Target, ts Document) Result {
	next := s.state
	next.Root = s.root
	next.RootVersion = s.trusted.Root.Signed.Version
	next.TimestampVersion = s.trusted.Timestamp.Signed.Version
	next.TimestampExpires = s.trusted.Timestamp.Signed.Expires
	next.SnapshotVersion = s.trusted.Snapshot.Signed.Version
	next.TargetsVersion = s.trusted.Targets[metadata.TARGETS].Signed.Version
	next.ETag = ts.ETag
	next.VerifiedAt = s.now
	result := Result{State: next, Targets: targets}
	if !ts.Date.IsZero() {
		result.ClockSkew = s.now.Sub(ts.Date)
		result.ClockSkewed = result.ClockSkew > MaxClockSkew || result.ClockSkew < -MaxClockSkew
	}
	return result
}

func requireDigest(meta *metadata.MetaFiles) error {
	if meta == nil {
		return fmt.Errorf("%w: a metadata entry is missing", ErrMalformed)
	}
	if _, ok := meta.Hashes[sha256Algorithm]; !ok || meta.Length < 1 {
		return fmt.Errorf("%w: a metadata entry has no sha256 or length", ErrMalformed)
	}
	return nil
}

func notFoundIsUnreachable(err error) error {
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	return err
}

func mapTUF(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, &metadata.ErrExpiredMetadata{}):
		return fmt.Errorf("%w: %w", ErrExpired, err)
	case errors.Is(err, &metadata.ErrBadVersionNumber{}):
		return fmt.Errorf("%w: %w", ErrRollback, err)
	case errors.Is(err, &metadata.ErrRepository{}):
		return fmt.Errorf("%w: %w", ErrSignatureInvalid, err)
	default:
		return fmt.Errorf("%w: %w", ErrMalformed, err)
	}
}

func (c *Client) Release(ctx context.Context, version string, targets map[string]Target) (Release, error) {
	if _, ok := prerelease(version); !ok {
		return Release{}, fmt.Errorf("%w: %q is not a version", ErrMalformed, version)
	}
	if c.targets == nil {
		return Release{}, fmt.Errorf("%w: the client has no targets source", ErrMalformed)
	}
	path := fmt.Sprintf(releasePathPattern, version)
	target, ok := targets[path]
	if !ok {
		return Release{}, fmt.Errorf("%w: the feed has no release file for %s", ErrMalformed, version)
	}
	if target.Length > MaxReleaseBytes {
		return Release{}, fmt.Errorf("%w: the release file of %s is %d bytes", ErrTooLarge, version, target.Length)
	}
	doc, err := c.targets.Fetch(ctx, path, target.Length, "")
	if err != nil {
		return Release{}, notFoundIsUnreachable(err)
	}
	sum := sha256.Sum256(doc.Body)
	if int64(len(doc.Body)) != target.Length || hex.EncodeToString(sum[:]) != target.Sha256 {
		return Release{}, fmt.Errorf("%w: the release file of %s does not match the signed length and hash", ErrSignatureInvalid, version)
	}
	rel, err := ParseRelease(doc.Body)
	if err != nil {
		return Release{}, err
	}
	if rel.Version != version {
		return Release{}, fmt.Errorf("%w: the release file says %s instead of %s", ErrMalformed, rel.Version, version)
	}
	return rel, nil
}
