package tufrepo

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const releaseFile = updatefeed.ReleaseTargetName

var ErrSigned = errors.New("the targets file is already signed")

func EncodeRelease(rel updatefeed.Release) ([]byte, error) {
	data, err := json.MarshalIndent(rel, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode the release file: %w", err)
	}
	data = append(data, '\n')
	if _, err := updatefeed.ParseRelease(data); err != nil {
		return nil, fmt.Errorf("the release file would not pass the client: %w", err)
	}
	return data, nil
}

func newTarget(length int64, sum string) (*metadata.TargetFiles, error) {
	raw, err := hex.DecodeString(sum)
	if err != nil {
		return nil, fmt.Errorf("a target hash is not hex: %w", err)
	}
	return &metadata.TargetFiles{Length: length, Hashes: metadata.Hashes{sha256Name: raw}}, nil
}

func ReleaseTargets(rel updatefeed.Release, releaseJSON []byte) (map[string]*metadata.TargetFiles, error) {
	prefix := "v" + rel.Version + "/"
	out := make(map[string]*metadata.TargetFiles, len(rel.Artifacts)+1)
	sum := sha256.Sum256(releaseJSON)
	target, err := newTarget(int64(len(releaseJSON)), hex.EncodeToString(sum[:]))
	if err != nil {
		return nil, err
	}
	out[prefix+releaseFile] = target
	for _, a := range rel.Artifacts {
		target, err := newTarget(a.Size, a.Sha256)
		if err != nil {
			return nil, err
		}
		out[prefix+a.Name] = target
	}
	return out, nil
}

func BuildTargets(previous []byte, add map[string]*metadata.TargetFiles, now time.Time) ([]byte, error) {
	next := metadata.Targets(now.UTC().Truncate(time.Second).Add(TargetsLifetime))
	next.Signed.Targets = map[string]*metadata.TargetFiles{}
	if len(previous) > 0 {
		old, err := metadata.Targets().FromBytes(previous)
		if err != nil {
			return nil, fmt.Errorf("read the previous targets: %w", err)
		}
		next.Signed.Version = old.Signed.Version + 1
		for path, file := range old.Signed.Targets {
			next.Signed.Targets[path] = file
		}
	}
	for path, file := range add {
		if _, exists := next.Signed.Targets[path]; exists {
			return nil, fmt.Errorf("the target %s is already in the feed, a release is never published twice", path)
		}
		next.Signed.Targets[path] = file
	}
	return encode(next)
}

func RenewTargets(previous []byte, now time.Time) ([]byte, error) {
	if len(previous) == 0 {
		return nil, fmt.Errorf("%w: there are no targets to renew", ErrNoMetadata)
	}
	return BuildTargets(previous, nil, now)
}

func Summary(unsigned []byte) (string, error) {
	targets, err := metadata.Targets().FromBytes(unsigned)
	if err != nil {
		return "", fmt.Errorf("read the targets: %w", err)
	}
	if len(targets.Signatures) != 0 {
		return "", ErrSigned
	}
	paths := make([]string, 0, len(targets.Signed.Targets))
	for path := range targets.Signed.Targets {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var out strings.Builder
	fmt.Fprintf(&out, "targets version %d, expires %s\n", targets.Signed.Version, targets.Signed.Expires.UTC().Format(time.RFC3339))
	for _, path := range paths {
		file := targets.Signed.Targets[path]
		fmt.Fprintf(&out, "%x  %10d  %s\n", []byte(file.Hashes[sha256Name]), file.Length, path)
	}
	return out.String(), nil
}

func SignTargets(unsigned []byte, key ed25519.PrivateKey, root []byte, now time.Time) ([]byte, int64, error) {
	targets, err := metadata.Targets().FromBytes(unsigned)
	if err != nil {
		return nil, 0, fmt.Errorf("read the targets: %w", err)
	}
	if len(targets.Signatures) != 0 {
		return nil, 0, ErrSigned
	}
	if targets.Signed.IsExpired(now.UTC()) {
		return nil, 0, fmt.Errorf("the targets file is already expired")
	}
	if err := signMeta(targets, key); err != nil {
		return nil, 0, err
	}
	trusted, err := metadata.Root().FromBytes(root)
	if err != nil {
		return nil, 0, fmt.Errorf("read the root: %w", err)
	}
	if err := trusted.VerifyDelegate(metadata.TARGETS, targets); err != nil {
		return nil, 0, fmt.Errorf("this key is not the targets key of the root: %w", err)
	}
	signed, err := encode(targets)
	return signed, targets.Signed.Version, err
}
