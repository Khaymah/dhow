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
}

func NewRoot(spec RootSpec) (*metadata.Metadata[metadata.RootType], error) {
	if spec.Version < 1 || len(spec.Root) == 0 {
		return nil, fmt.Errorf("a root needs a version and at least one root key")
	}
	root := metadata.Root(spec.Expires.UTC())
	root.Signed.Version = spec.Version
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
	return root, nil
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
