package tufrepo

import (
	"crypto/ed25519"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

type RotateOptions struct {
	CurrentRoot    []byte
	OldKeys        []ed25519.PrivateKey
	NewDirs        []string
	NewPassphrases []string
	Threshold      int
	WorkFactor     int
	Out            string
	Now            time.Time

	NewTimestampKey   string
	NewSnapshotKey    string
	NewTargetsKey     string
	TargetsPassphrase string
}

type RotateResult struct {
	Version int64
	Files   []string
}

func (o RotateOptions) validate() error {
	if len(o.NewDirs) != len(o.NewPassphrases) {
		return fmt.Errorf("%w: give one directory and one passphrase for each new root key", ErrCeremony)
	}
	if o.NewTargetsKey != "" {
		if err := CheckPassphrase(o.TargetsPassphrase); err != nil {
			return err
		}
	}
	if len(o.NewDirs) == 0 {
		return nil
	}
	if o.Threshold < 1 || o.Threshold > len(o.NewDirs) {
		return fmt.Errorf("%w: the root threshold must be between 1 and the number of new root keys", ErrCeremony)
	}
	dirs := map[string]bool{canonDir(o.Out): true}
	seen := map[string]bool{}
	if o.NewTargetsKey != "" {
		seen[o.TargetsPassphrase] = true
	}
	for i, dir := range o.NewDirs {
		clean := canonDir(dir)
		if dirs[clean] {
			return fmt.Errorf("%w: every root key goes to its own directory, one for each USB stick", ErrCeremony)
		}
		dirs[clean] = true
		if err := CheckPassphrase(o.NewPassphrases[i]); err != nil {
			return err
		}
		if seen[o.NewPassphrases[i]] {
			return fmt.Errorf("%w: every key needs its own passphrase", ErrCeremony)
		}
		seen[o.NewPassphrases[i]] = true
	}
	return nil
}

func RotateRootKeys(o RotateOptions) (RotateResult, error) {
	if err := o.validate(); err != nil {
		return RotateResult{}, err
	}
	current, err := metadata.Root().FromBytes(o.CurrentRoot)
	if err != nil {
		return RotateResult{}, fmt.Errorf("read the current root: %w", err)
	}
	test, err := updatefeed.IsTestRoot(o.CurrentRoot)
	if err != nil {
		return RotateResult{}, err
	}
	if len(o.NewDirs) > 0 && !test && o.Threshold < MinRootThreshold {
		return RotateResult{}, fmt.Errorf("%w: a real root needs a threshold of at least %d", ErrCeremony, MinRootThreshold)
	}
	for _, dir := range append([]string{o.Out}, o.NewDirs...) {
		if err := emptyDir(dir); err != nil {
			return RotateResult{}, err
		}
	}
	newKeys, err := generateKeys(len(o.NewDirs))
	if err != nil {
		return RotateResult{}, err
	}
	change := RootChange{Expires: o.Now.UTC().Truncate(time.Second).Add(RootLifetime)}
	if len(newKeys) > 0 {
		change.Root, change.Threshold = publics(newKeys), o.Threshold
	}
	role, err := newRoleKeys(o)
	if err != nil {
		return RotateResult{}, err
	}
	change.Targets, change.Snapshot, change.Timestamp = role.targets, role.snapshot, role.timestamp
	signers := append(append([]ed25519.PrivateKey(nil), o.OldKeys...), newKeys...)
	data, err := RotateRoot(o.CurrentRoot, change, signers...)
	if err != nil {
		return RotateResult{}, err
	}
	version := current.Signed.Version + 1
	name := VersionedName(version, "root")
	var files []string
	for i, dir := range o.NewDirs {
		sealed, err := Seal(newKeys[i], o.NewPassphrases[i], o.WorkFactor)
		if err != nil {
			return RotateResult{}, err
		}
		written, err := writeSet(dir, map[string][]byte{name: data, RootKeyFile(i + 1): sealed})
		if err != nil {
			return RotateResult{}, err
		}
		files = append(files, written...)
	}
	if err := WriteFile(o.Out, name, data); err != nil {
		return RotateResult{}, err
	}
	extra, err := writeRoleKeys(o, role)
	if err != nil {
		return RotateResult{}, err
	}
	files = append(files, filepath.Join(o.Out, name))
	return RotateResult{Version: version, Files: append(files, extra...)}, nil
}

type roleKeys struct {
	targets   ed25519.PublicKey
	snapshot  ed25519.PublicKey
	timestamp ed25519.PublicKey
	keys      map[string]ed25519.PrivateKey
}

func newRoleKeys(o RotateOptions) (roleKeys, error) {
	out := roleKeys{keys: map[string]ed25519.PrivateKey{}}
	for path, target := range map[string]*ed25519.PublicKey{o.NewTargetsKey: &out.targets, o.NewSnapshotKey: &out.snapshot, o.NewTimestampKey: &out.timestamp} {
		if path == "" {
			continue
		}
		key, err := GenerateKey()
		if err != nil {
			return roleKeys{}, err
		}
		out.keys[path] = key
		*target = publicOf(key)
	}
	return out, nil
}

func writeRoleKeys(o RotateOptions, role roleKeys) ([]string, error) {
	var written []string
	for path, key := range role.keys {
		data := []byte(EncodeSeed(key) + "\n")
		if path == o.NewTargetsKey {
			sealed, err := Seal(key, o.TargetsPassphrase, o.WorkFactor)
			if err != nil {
				return nil, err
			}
			data = sealed
		}
		if err := writePrivate(path, data); err != nil {
			return nil, err
		}
		written = append(written, path)
	}
	sort.Strings(written)
	return written, nil
}
