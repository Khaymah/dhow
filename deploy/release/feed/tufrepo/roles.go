package tufrepo

import (
	"crypto/ed25519"
	"fmt"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	TimestampLifetime = 7 * 24 * time.Hour
	SnapshotLifetime  = 7 * 24 * time.Hour
	TargetsLifetime   = 180 * 24 * time.Hour
	RootLifetime      = 1825 * 24 * time.Hour
	TestRootLifetime  = 3650 * 24 * time.Hour
	RootKeyCount      = 2
)

type RootSpec struct {
	Version   int64
	Expires   time.Time
	Root      []ed25519.PublicKey
	Targets   ed25519.PublicKey
	Snapshot  ed25519.PublicKey
	Timestamp ed25519.PublicKey
	Test      bool
	Threshold int
}

func NewRoot(spec RootSpec) (*metadata.Metadata[metadata.RootType], error) {
	if spec.Version < 1 || len(spec.Root) == 0 {
		return nil, fmt.Errorf("a root needs a version and at least one root key")
	}
	root := metadata.Root(spec.Expires.UTC())
	root.Signed.Version = spec.Version
	if spec.Threshold > len(spec.Root) {
		return nil, fmt.Errorf("the root threshold %d is more than the %d root keys", spec.Threshold, len(spec.Root))
	}
	if spec.Test {
		root.Signed.UnrecognizedFields = map[string]any{updatefeed.TestRootMarker: true}
	}
	assignments := map[string][]ed25519.PublicKey{
		metadata.ROOT:      spec.Root,
		metadata.TARGETS:   {spec.Targets},
		metadata.SNAPSHOT:  {spec.Snapshot},
		metadata.TIMESTAMP: {spec.Timestamp},
	}
	for role, keys := range assignments {
		for _, pub := range keys {
			key, err := metadata.KeyFromPublicKey(pub)
			if err != nil {
				return nil, fmt.Errorf("describe the %s key: %w", role, err)
			}
			if err := root.Signed.AddKey(key, role); err != nil {
				return nil, fmt.Errorf("add the %s key: %w", role, err)
			}
		}
	}
	if spec.Threshold > 0 {
		root.Signed.Roles[metadata.ROOT].Threshold = spec.Threshold
	}
	return root, nil
}

type RootChange struct {
	Expires   time.Time
	Root      []ed25519.PublicKey
	Threshold int
	Targets   ed25519.PublicKey
	Snapshot  ed25519.PublicKey
	Timestamp ed25519.PublicKey
}

func replaceKeys(signed *metadata.RootType, role string, keys []ed25519.PublicKey) error {
	for _, id := range append([]string(nil), signed.Roles[role].KeyIDs...) {
		if err := signed.RevokeKey(id, role); err != nil {
			return fmt.Errorf("remove a %s key: %w", role, err)
		}
	}
	for _, pub := range keys {
		key, err := metadata.KeyFromPublicKey(pub)
		if err != nil {
			return fmt.Errorf("describe the %s key: %w", role, err)
		}
		if err := signed.AddKey(key, role); err != nil {
			return fmt.Errorf("add the %s key: %w", role, err)
		}
	}
	return nil
}

func RotateRoot(previous []byte, change RootChange, signers ...ed25519.PrivateKey) ([]byte, error) {
	old, err := metadata.Root().FromBytes(previous)
	if err != nil {
		return nil, fmt.Errorf("read the current root: %w", err)
	}
	next, err := metadata.Root().FromBytes(previous)
	if err != nil {
		return nil, fmt.Errorf("read the current root: %w", err)
	}
	next.Signatures = nil
	next.Signed.Version = old.Signed.Version + 1
	next.Signed.Expires = change.Expires.UTC().Truncate(time.Second)
	replacements := map[string][]ed25519.PublicKey{
		metadata.ROOT: change.Root, metadata.TARGETS: {change.Targets}, metadata.SNAPSHOT: {change.Snapshot}, metadata.TIMESTAMP: {change.Timestamp},
	}
	for role, keys := range replacements {
		if len(keys) == 0 || keys[0] == nil {
			continue
		}
		if err := replaceKeys(&next.Signed, role, keys); err != nil {
			return nil, err
		}
	}
	if change.Threshold > 0 {
		next.Signed.Roles[metadata.ROOT].Threshold = change.Threshold
	}
	for _, key := range signers {
		if err := signMeta(next, key); err != nil {
			return nil, err
		}
	}
	if err := old.VerifyDelegate(metadata.ROOT, next); err != nil {
		return nil, fmt.Errorf("the new root is not signed by enough of the current root keys: %w", err)
	}
	if err := next.VerifyDelegate(metadata.ROOT, next); err != nil {
		return nil, fmt.Errorf("the new root is not signed by enough of its own root keys: %w", err)
	}
	return encode(next)
}

func SignRoot(root *metadata.Metadata[metadata.RootType], keys ...ed25519.PrivateKey) ([]byte, error) {
	root.Signatures = nil
	for _, key := range keys {
		if err := signMeta(root, key); err != nil {
			return nil, err
		}
	}
	if err := root.VerifyDelegate(metadata.ROOT, root); err != nil {
		return nil, fmt.Errorf("the signed root does not verify: %w", err)
	}
	return encode(root)
}

func encode[T metadata.Roles](meta *metadata.Metadata[T]) ([]byte, error) {
	data, err := meta.ToBytes(true)
	if err != nil {
		return nil, fmt.Errorf("encode the metadata: %w", err)
	}
	return append(data, '\n'), nil
}
