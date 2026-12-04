package tufrepo

import (
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	privatePerm   = 0o600
	privateDir    = 0o700
	RootFile      = "1.root.json"
	TargetsKey    = "targets.key.age"
	SnapshotKey   = "snapshot.key"
	TimestampKey  = "timestamp.key"
	OnlineDir     = "online"
	PublicKeyList = "public-keys.txt"
	SumsFile      = "SHA256SUMS"
)

var ErrNotEmpty = errors.New("the output directory is not empty")

type InitOptions struct {
	Dir        string
	Passphrase string
	WorkFactor int
	Test       bool
	Now        time.Time
}

type InitResult struct {
	Files []string
}

func RootKeyFile(n int) string {
	return fmt.Sprintf("root-%d.key.age", n)
}

func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", dir, err)
	}
	if len(entries) > 0 {
		return fmt.Errorf("%w: %s", ErrNotEmpty, dir)
	}
	return nil
}

func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), privateDir); err != nil {
		return fmt.Errorf("create the directory of %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, privatePerm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func InitKeys(o InitOptions) (InitResult, error) {
	if err := CheckPassphrase(o.Passphrase); err != nil {
		return InitResult{}, err
	}
	if err := emptyDir(o.Dir); err != nil {
		return InitResult{}, err
	}
	keys := make(map[string]ed25519.PrivateKey)
	for _, name := range []string{RootKeyFile(1), RootKeyFile(2), TargetsKey, SnapshotKey, TimestampKey} {
		key, err := GenerateKey()
		if err != nil {
			return InitResult{}, err
		}
		keys[name] = key
	}
	lifetime := RootLifetime
	if o.Test {
		lifetime = TestRootLifetime
	}
	root, err := NewRoot(RootSpec{
		Version: 1, Expires: o.Now.UTC().Truncate(time.Second).Add(lifetime), Test: o.Test,
		Root:      []ed25519.PublicKey{publicOf(keys[RootKeyFile(1)]), publicOf(keys[RootKeyFile(2)])},
		Targets:   publicOf(keys[TargetsKey]),
		Snapshot:  publicOf(keys[SnapshotKey]),
		Timestamp: publicOf(keys[TimestampKey]),
	})
	if err != nil {
		return InitResult{}, err
	}
	signed, err := SignRoot(root, keys[RootKeyFile(1)], keys[RootKeyFile(2)])
	if err != nil {
		return InitResult{}, err
	}
	files, err := writeCeremony(o, keys, signed)
	if err != nil {
		return InitResult{}, err
	}
	return InitResult{Files: files}, nil
}

func publicOf(priv ed25519.PrivateKey) ed25519.PublicKey {
	pub, _ := priv.Public().(ed25519.PublicKey)
	return pub
}

func writeCeremony(o InitOptions, keys map[string]ed25519.PrivateKey, root []byte) ([]string, error) {
	files := map[string][]byte{RootFile: root}
	for _, name := range []string{RootKeyFile(1), RootKeyFile(2), TargetsKey} {
		sealed, err := Seal(keys[name], o.Passphrase, o.WorkFactor)
		if err != nil {
			return nil, err
		}
		files[name] = sealed
	}
	listing, err := publicListing(keys)
	if err != nil {
		return nil, err
	}
	files[PublicKeyList] = []byte(listing)
	files[SumsFile] = sums(files)
	files[filepath.Join(OnlineDir, SnapshotKey)] = []byte(EncodeSeed(keys[SnapshotKey]) + "\n")
	files[filepath.Join(OnlineDir, TimestampKey)] = []byte(EncodeSeed(keys[TimestampKey]) + "\n")
	names := make([]string, 0, len(files))
	for name, data := range files {
		if err := writePrivate(filepath.Join(o.Dir, name), data); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func publicListing(keys map[string]ed25519.PrivateKey) (string, error) {
	names := make([]string, 0, len(keys))
	for name := range keys {
		names = append(names, name)
	}
	sort.Strings(names)
	var out strings.Builder
	for _, name := range names {
		id, err := KeyID(publicOf(keys[name]))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "%s  %s  %x\n", strings.TrimSuffix(strings.TrimSuffix(name, ".age"), ".key"), id, []byte(publicOf(keys[name])))
	}
	return out.String(), nil
}

func sums(files map[string][]byte) []byte {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var out strings.Builder
	for _, name := range names {
		fmt.Fprintf(&out, "%x  %s\n", sha256.Sum256(files[name]), name)
	}
	return []byte(out.String())
}
