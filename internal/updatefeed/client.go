package updatefeed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"
	"github.com/theupdateframework/go-tuf/v2/metadata/trustedmetadata"
)

const DefaultImageRepository = "ghcr.io/khaymah/dhow"

const (
	MaxRootBytes       = 64 << 10
	MaxTimestampBytes  = 16 << 10
	MaxSnapshotBytes   = 64 << 10
	MaxTargetsBytes    = 1 << 20
	MaxRootRotations   = 256
	MaxClockSkew       = 5 * time.Minute
	MaxTimestampAhead  = 10 * 24 * time.Hour
	MaxSnapshotAhead   = 10 * 24 * time.Hour
	MaxTargetsAhead    = 210 * 24 * time.Hour
	MaxVersion         = 1<<31 - 1
	StateVersion       = 1
	maxETagLength      = 256
	ReleaseTargetName  = "dhow-release.json"
	snapshotFile       = "snapshot.json"
	targetsFile        = "targets.json"
	timestampFile      = "timestamp.json"
	sha256Algorithm    = "sha256"
	releasePathPattern = "v%s/" + ReleaseTargetName
)

type State struct {
	Version          int
	Anchor           string
	RootVersion      int64
	TimestampVersion int64
	SnapshotVersion  int64
	TargetsVersion   int64
	RoleKeys         map[string]string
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
	Root            []byte
	Metadata        Source
	Targets         Source
	Now             func() time.Time
	ImageRepository string
}

type Client struct {
	root      []byte
	anchor    string
	metadata  Source
	targets   Source
	now       func() time.Time
	imageRepo string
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
	imageRepo := o.ImageRepository
	if imageRepo == "" {
		imageRepo = DefaultImageRepository
	}
	sum := sha256.Sum256(root)
	return &Client{root: root, anchor: hex.EncodeToString(sum[:]), metadata: o.Metadata, targets: o.Targets, now: now, imageRepo: imageRepo}, nil
}

type session struct {
	client  *Client
	state   State
	now     time.Time
	trusted *trustedmetadata.TrustedMetadata
	changed bool
}

func (c *Client) Refresh(ctx context.Context, state State) (Result, error) {
	if state.Version != StateVersion && !state.isZero() {
		return Result{}, fmt.Errorf("%w: the stored state has version %d", ErrMalformed, state.Version)
	}
	now := c.now().UTC()
	if state.VerifiedAt.After(now) {
		now = state.VerifiedAt
	}
	if state.Anchor != c.anchor {
		state = State{}
	}
	trusted, err := trustedmetadata.New(c.root)
	if err != nil {
		return Result{}, mapTUF(err)
	}
	trusted.RefTime = now
	s := &session{client: c, state: state, now: now, trusted: trusted}
	if err := s.advanceRoot(ctx); err != nil {
		return Result{}, err
	}
	if s.trusted.Root.Signed.Version < s.state.RootVersion {
		return Result{}, fmt.Errorf("%w: the feed serves root %d after root %d was seen", ErrRollback, s.trusted.Root.Signed.Version, s.state.RootVersion)
	}
	s.resetForRoot()
	doc, unchanged, err := s.timestamp(ctx)
	if err != nil {
		return Result{}, err
	}
	if unchanged {
		return Result{State: s.state, Unchanged: true}, nil
	}
	if err := s.snapshot(ctx); err != nil {
		return Result{}, err
	}
	targets, err := s.targets(ctx)
	if err != nil {
		return Result{}, err
	}
	return s.result(targets, doc), nil
}

func (s State) isZero() bool {
	return s.Version == 0 && s.Anchor == "" && s.RootVersion == 0 && s.TimestampVersion == 0 && s.SnapshotVersion == 0 &&
		s.TargetsVersion == 0 && len(s.RoleKeys) == 0 && s.TimestampExpires.IsZero() && s.ETag == "" && s.VerifiedAt.IsZero()
}

func roleFingerprint(root *metadata.Metadata[metadata.RootType], role string) string {
	r := root.Signed.Roles[role]
	if r == nil {
		return ""
	}
	ids := append([]string(nil), r.KeyIDs...)
	sort.Strings(ids)
	return fmt.Sprintf("%d:%s", r.Threshold, strings.Join(ids, ","))
}

func (s *session) currentKeys() map[string]string {
	keys := make(map[string]string, 3)
	for _, role := range []string{metadata.TIMESTAMP, metadata.SNAPSHOT, metadata.TARGETS} {
		keys[role] = roleFingerprint(s.trusted.Root, role)
	}
	return keys
}

func (s *session) resetForRoot() {
	current := s.currentKeys()
	previous := s.state.RoleKeys
	s.changed = s.state.RootVersion != s.trusted.Root.Signed.Version
	if previous == nil {
		return
	}
	if previous[metadata.TIMESTAMP] != current[metadata.TIMESTAMP] {
		s.state.TimestampVersion, s.state.SnapshotVersion = 0, 0
		s.state.TimestampExpires, s.state.ETag = time.Time{}, ""
	}
	if previous[metadata.SNAPSHOT] != current[metadata.SNAPSHOT] {
		s.state.SnapshotVersion, s.state.TargetsVersion = 0, 0
	}
	if previous[metadata.TARGETS] != current[metadata.TARGETS] {
		s.state.TargetsVersion = 0
	}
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
	}
	return fmt.Errorf("%w: more than %d root changes in a row", ErrMalformed, MaxRootRotations)
}

func (s *session) timestamp(ctx context.Context) (Document, bool, error) {
	etag := ""
	if s.state.TimestampVersion > 0 && !s.changed && len(s.state.ETag) <= maxETagLength {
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
	meta := ts.Signed.Meta[snapshotFile]
	if err := s.checkTimestamp(ts, meta); err != nil {
		return doc, false, err
	}
	return doc, false, nil
}

func (s *session) checkTimestamp(ts *metadata.Metadata[metadata.TimestampType], meta *metadata.MetaFiles) error {
	if ts.Signed.Version > MaxVersion || meta == nil || meta.Version > MaxVersion {
		return fmt.Errorf("%w: a version number is out of range", ErrMalformed)
	}
	if ts.Signed.Expires.After(s.now.Add(MaxTimestampAhead)) {
		return fmt.Errorf("%w: the timestamp lives longer than %s", ErrMalformed, MaxTimestampAhead)
	}
	if ts.Signed.Version < s.state.TimestampVersion || meta.Version < s.state.SnapshotVersion {
		return fmt.Errorf("%w: the timestamp or the snapshot is older than the last one seen", ErrRollback)
	}
	return nil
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
	if snap.Signed.Expires.After(s.now.Add(MaxSnapshotAhead)) {
		return fmt.Errorf("%w: the snapshot lives longer than %s", ErrMalformed, MaxSnapshotAhead)
	}
	tm := snap.Signed.Meta[targetsFile]
	if tm == nil || tm.Version > MaxVersion {
		return fmt.Errorf("%w: the snapshot has no usable targets entry", ErrMalformed)
	}
	if tm.Version < s.state.TargetsVersion {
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
	if targets.Signed.Expires.After(s.now.Add(MaxTargetsAhead)) {
		return nil, fmt.Errorf("%w: the targets live longer than %s", ErrMalformed, MaxTargetsAhead)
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
	next := State{
		Version: StateVersion, Anchor: s.client.anchor, RoleKeys: s.currentKeys(),
		RootVersion:      s.trusted.Root.Signed.Version,
		TimestampVersion: s.trusted.Timestamp.Signed.Version,
		TimestampExpires: s.trusted.Timestamp.Signed.Expires,
		SnapshotVersion:  s.trusted.Snapshot.Signed.Version,
		TargetsVersion:   s.trusted.Targets[metadata.TARGETS].Signed.Version,
		VerifiedAt:       s.now,
	}
	if len(ts.ETag) <= maxETagLength {
		next.ETag = ts.ETag
	}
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
	case errors.Is(err, &metadata.ErrUnsignedMetadata{}), errors.Is(err, &metadata.ErrLengthOrHashMismatch{}):
		return fmt.Errorf("%w: %w", ErrSignatureInvalid, err)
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
	if rel.Image.Repository != c.imageRepo {
		return Release{}, fmt.Errorf("%w: the release names the image repository %q", ErrMalformed, rel.Image.Repository)
	}
	if rel.Version != version {
		return Release{}, fmt.Errorf("%w: the release file says %s instead of %s", ErrMalformed, rel.Version, version)
	}
	return rel, nil
}
