package updatefeed

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/theupdateframework/go-tuf/v2/metadata"
)

const (
	TestRootMarker = "x-dhow-test-root"
	RootPath       = "internal/updatefeed/root/1.root.json"
)

//go:embed root/1.root.json
var embeddedRoot []byte

func EmbeddedRoot() []byte {
	return append([]byte(nil), embeddedRoot...)
}

func IsTestRoot(root []byte) (bool, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(root, &doc); err != nil {
		return false, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	var signed map[string]json.RawMessage
	if err := json.Unmarshal(doc["signed"], &signed); err != nil {
		return false, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	raw, ok := signed[TestRootMarker]
	if !ok {
		return false, nil
	}
	var marked bool
	if err := json.Unmarshal(raw, &marked); err != nil {
		return false, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return marked, nil
}

func parseRoot(data []byte) (*metadata.Metadata[metadata.RootType], error) {
	root, err := metadata.Root().FromBytes(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if root.Signed.Type != metadata.ROOT {
		return nil, fmt.Errorf("%w: the file is not a root", ErrMalformed)
	}
	if err := root.VerifyDelegate(metadata.ROOT, root); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSignatureInvalid, err)
	}
	if !root.Signed.ConsistentSnapshot {
		return nil, fmt.Errorf("%w: the root must use consistent snapshots", ErrMalformed)
	}
	return root, nil
}
