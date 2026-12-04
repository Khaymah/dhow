package tufrepo

import (
	"crypto/ed25519"
	"fmt"
	"path/filepath"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"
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
}

type RotateResult struct {
	Version int64
	Files   []string
}

func (o RotateOptions) validate() error {
	if len(o.NewDirs) != len(o.NewPassphrases) {
		return fmt.Errorf("%w: give one directory and one passphrase for each new root key", ErrCeremony)
	}
	if len(o.NewDirs) == 0 {
		return nil
	}
	if o.Threshold < 1 || o.Threshold > len(o.NewDirs) {
		return fmt.Errorf("%w: the root threshold must be between 1 and the number of new root keys", ErrCeremony)
	}
	dirs := map[string]bool{filepath.Clean(o.Out): true}
	seen := map[string]bool{}
	for i, dir := range o.NewDirs {
		clean := filepath.Clean(dir)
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
	return RotateResult{Version: version, Files: append(files, filepath.Join(o.Out, name))}, nil
}
