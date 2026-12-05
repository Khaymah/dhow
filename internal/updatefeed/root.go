package updatefeed

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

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

var ErrTestRoot = errors.New("the root is a test root")

var testRootKeyIDs = []string{
	"9dd42ddac831e6b82f765a9aba0282c0aa6ecf4336a125c4007da357162e3684",
	"077180add9e316538f51f6e2e2c0a8630e58165791ceda28162561c64c086c66",
	"999a169e8e2348ed2e17678c662f12f9ba5f42fb0b5ee0c5f5a159bb6c6e27f1",
	"56a4a5f36fc0091eb1690d207f6c28f5df4983234a495c0d39d0003f1275ead4",
	"dc855f156743e37350bf4a0e72a6ec677d60dae7f7b674549145916b45abde2a",
}

func DeniedRootKeyIDs() []string {
	return append([]string(nil), testRootKeyIDs...)
}

func CheckReleaseRoot(root []byte) error {
	return CheckRootDenying(root, testRootKeyIDs)
}

func CheckRootDenying(root []byte, denied []string) error {
	parsed, err := parseRoot(root)
	if err != nil {
		return err
	}
	marked, err := IsTestRoot(root)
	if err != nil {
		return err
	}
	if marked {
		return fmt.Errorf("%w: it carries the test marker", ErrTestRoot)
	}
	for id := range parsed.Signed.Keys {
		if slices.Contains(denied, id) {
			return fmt.Errorf("%w: it uses the key %s of the committed test root", ErrTestRoot, id)
		}
	}
	return nil
}
