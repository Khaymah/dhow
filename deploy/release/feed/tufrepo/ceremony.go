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
	privatePerm      = 0o600
	privateDir       = 0o700
	RootFile         = "1.root.json"
	TargetsKey       = "targets.key.age"
	SnapshotKey      = "snapshot.key"
	TimestampKey     = "timestamp.key"
	OnlineDir        = "online"
	PublicKeyList    = "public-keys.txt"
	SumsFile         = "SHA256SUMS"
	MinRootThreshold = 2
)

var (
	ErrNotEmpty = errors.New("the output directory is not empty")
	ErrCeremony = errors.New("the ceremony settings are not valid")
)

type InitOptions struct {
	Dir               string
	RootDirs          []string
	RootPassphrases   []string
	TargetsPassphrase string
	Threshold         int
	WorkFactor        int
	Test              bool
	Now               time.Time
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

func canonDir(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	rest := ""
	for current := abs; ; current = filepath.Dir(current) {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(resolved, rest)
		}
		rest = filepath.Join(filepath.Base(current), rest)
		if filepath.Dir(current) == current {
			return abs
		}
	}
}

func (o InitOptions) validate() error {
	keys := len(o.RootDirs)
	switch {
	case keys == 0 || keys != len(o.RootPassphrases):
		return fmt.Errorf("%w: give one directory and one passphrase for each root key", ErrCeremony)
	case o.Threshold < 1 || o.Threshold > keys:
		return fmt.Errorf("%w: the root threshold must be between 1 and the number of root keys", ErrCeremony)
	case !o.Test && o.Threshold < MinRootThreshold:
		return fmt.Errorf("%w: a real root needs a threshold of at least %d", ErrCeremony, MinRootThreshold)
	}
	dirs := map[string]bool{canonDir(o.Dir): true}
	for _, dir := range o.RootDirs {
		clean := canonDir(dir)
		if dirs[clean] {
			return fmt.Errorf("%w: every root key goes to its own directory, one for each USB stick", ErrCeremony)
		}
		dirs[clean] = true
	}
	seen := map[string]bool{}
	for _, phrase := range append(append([]string(nil), o.RootPassphrases...), o.TargetsPassphrase) {
		if err := CheckPassphrase(phrase); err != nil {
			return err
		}
		if seen[phrase] {
			return fmt.Errorf("%w: every key needs its own passphrase", ErrCeremony)
		}
		seen[phrase] = true
	}
	return nil
}

func InitKeys(o InitOptions) (InitResult, error) {
	if err := o.validate(); err != nil {
		return InitResult{}, err
	}
	for _, dir := range append([]string{o.Dir}, o.RootDirs...) {
		if err := emptyDir(dir); err != nil {
			return InitResult{}, err
		}
	}
	rootKeys, err := generateKeys(len(o.RootDirs))
	if err != nil {
		return InitResult{}, err
	}
	others, err := generateKeys(3)
	if err != nil {
		return InitResult{}, err
	}
	targets, snapshot, timestamp := others[0], others[1], others[2]
	lifetime := RootLifetime
	if o.Test {
		lifetime = TestRootLifetime
	}
	root, err := NewRoot(RootSpec{
		Version: 1, Expires: o.Now.UTC().Truncate(time.Second).Add(lifetime), Test: o.Test, Threshold: o.Threshold,
		Root: publics(rootKeys), Targets: publicOf(targets), Snapshot: publicOf(snapshot), Timestamp: publicOf(timestamp),
	})
	if err != nil {
		return InitResult{}, err
	}
	signed, err := SignRoot(root, rootKeys...)
	if err != nil {
		return InitResult{}, err
	}
	return writeCeremony(o, ceremonyKeys{root: rootKeys, targets: targets, snapshot: snapshot, timestamp: timestamp}, signed)
}

type ceremonyKeys struct {
	root      []ed25519.PrivateKey
	targets   ed25519.PrivateKey
	snapshot  ed25519.PrivateKey
	timestamp ed25519.PrivateKey
}

func generateKeys(n int) ([]ed25519.PrivateKey, error) {
	keys := make([]ed25519.PrivateKey, 0, n)
	for range n {
		key, err := GenerateKey()
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func publicOf(priv ed25519.PrivateKey) ed25519.PublicKey {
	pub, _ := priv.Public().(ed25519.PublicKey)
	return pub
}

func publics(keys []ed25519.PrivateKey) []ed25519.PublicKey {
	out := make([]ed25519.PublicKey, 0, len(keys))
	for _, key := range keys {
		out = append(out, publicOf(key))
	}
	return out
}

func writeSet(dir string, files map[string][]byte) ([]string, error) {
	files[SumsFile] = sums(files)
	names := make([]string, 0, len(files))
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := writePrivate(path, data); err != nil {
			return nil, err
		}
		names = append(names, path)
	}
	sort.Strings(names)
	return names, nil
}

func writeCeremony(o InitOptions, keys ceremonyKeys, root []byte) (InitResult, error) {
	var written []string
	for i, dir := range o.RootDirs {
		sealed, err := Seal(keys.root[i], o.RootPassphrases[i], o.WorkFactor)
		if err != nil {
			return InitResult{}, err
		}
		names, err := writeSet(dir, map[string][]byte{RootFile: root, RootKeyFile(i + 1): sealed})
		if err != nil {
			return InitResult{}, err
		}
		written = append(written, names...)
	}
	sealed, err := Seal(keys.targets, o.TargetsPassphrase, o.WorkFactor)
	if err != nil {
		return InitResult{}, err
	}
	listing, err := publicListing(keys)
	if err != nil {
		return InitResult{}, err
	}
	primary := map[string][]byte{RootFile: root, TargetsKey: sealed, PublicKeyList: []byte(listing)}
	names, err := writeSet(o.Dir, primary)
	if err != nil {
		return InitResult{}, err
	}
	written = append(written, names...)
	for name, key := range map[string]ed25519.PrivateKey{SnapshotKey: keys.snapshot, TimestampKey: keys.timestamp} {
		path := filepath.Join(o.Dir, OnlineDir, name)
		if err := writePrivate(path, []byte(EncodeSeed(key)+"\n")); err != nil {
			return InitResult{}, err
		}
		written = append(written, path)
	}
	sort.Strings(written)
	return InitResult{Files: written}, nil
}

func publicListing(keys ceremonyKeys) (string, error) {
	var out strings.Builder
	entries := []struct {
		name string
		key  ed25519.PrivateKey
	}{{"targets", keys.targets}, {"snapshot", keys.snapshot}, {"timestamp", keys.timestamp}}
	for i, key := range keys.root {
		entries = append(entries, struct {
			name string
			key  ed25519.PrivateKey
		}{fmt.Sprintf("root-%d", i+1), key})
	}
	for _, e := range entries {
		id, err := KeyID(publicOf(e.key))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "%s  %s  %x\n", e.name, id, []byte(publicOf(e.key)))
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
