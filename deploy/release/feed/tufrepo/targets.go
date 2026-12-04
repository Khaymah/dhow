package tufrepo

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const releaseFile = updatefeed.ReleaseTargetName

var (
	ErrSigned     = errors.New("the targets file is already signed")
	ErrAppendOnly = errors.New("the targets do not extend the verified previous targets")
)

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
	data, err := encode(next)
	if err != nil {
		return nil, err
	}
	if len(data) >= updatefeed.MaxTargetsBytes {
		return nil, fmt.Errorf("the targets file is %d bytes and the client reads at most %d", len(data), updatefeed.MaxTargetsBytes)
	}
	return data, nil
}

func RenewTargets(previous []byte, now time.Time) ([]byte, error) {
	if len(previous) == 0 {
		return nil, fmt.Errorf("%w: there are no targets to renew", ErrNoMetadata)
	}
	return BuildTargets(previous, nil, now)
}

func parseTargets(data []byte) (*metadata.Metadata[metadata.TargetsType], error) {
	targets, err := metadata.Targets().FromBytes(data)
	if err != nil {
		return nil, fmt.Errorf("read the targets: %w", err)
	}
	return targets, nil
}

func TargetsVersion(data []byte) (int64, error) {
	targets, err := parseTargets(data)
	if err != nil {
		return 0, err
	}
	return targets.Signed.Version, nil
}

func sameTarget(a, b *metadata.TargetFiles) bool {
	return a.Length == b.Length && a.Hashes.Equal(b.Hashes)
}

func CheckAppendOnly(previous, unsigned []byte) ([]string, error) {
	next, err := parseTargets(unsigned)
	if err != nil {
		return nil, err
	}
	var old *metadata.Metadata[metadata.TargetsType]
	if len(previous) > 0 {
		if old, err = parseTargets(previous); err != nil {
			return nil, err
		}
	}
	wantVersion := int64(1)
	if old != nil {
		wantVersion = old.Signed.Version + 1
		for path, file := range old.Signed.Targets {
			if now, ok := next.Signed.Targets[path]; !ok || !sameTarget(file, now) {
				return nil, fmt.Errorf("%w: %s is removed or changed against the verified previous targets", ErrAppendOnly, path)
			}
		}
	}
	if next.Signed.Version != wantVersion {
		return nil, fmt.Errorf("%w: the version is %d and it must be %d", ErrAppendOnly, next.Signed.Version, wantVersion)
	}
	var added []string
	for path := range next.Signed.Targets {
		if old == nil || old.Signed.Targets[path] == nil {
			added = append(added, path)
		}
	}
	sort.Strings(added)
	return added, nil
}

func Summary(unsigned, previous []byte) (string, error) {
	targets, err := parseTargets(unsigned)
	if err != nil {
		return "", err
	}
	if len(targets.Signatures) != 0 {
		return "", ErrSigned
	}
	added, err := CheckAppendOnly(previous, unsigned)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "targets version %d, expires %s\n", targets.Signed.Version, targets.Signed.Expires.UTC().Format(time.RFC3339))
	fmt.Fprintf(&out, "unchanged from the verified previous targets: %d entries\n", len(targets.Signed.Targets)-len(added))
	fmt.Fprintf(&out, "added: %d entries\n", len(added))
	for _, path := range added {
		file := targets.Signed.Targets[path]
		fmt.Fprintf(&out, "+ %x  %10d  %s\n", []byte(file.Hashes[sha256Name]), file.Length, path)
	}
	return out.String(), nil
}

func CheckRelease(releaseJSON, unsigned []byte) (updatefeed.Release, string, error) {
	rel, err := updatefeed.ParseRelease(releaseJSON)
	if err != nil {
		return updatefeed.Release{}, "", err
	}
	targets, err := parseTargets(unsigned)
	if err != nil {
		return updatefeed.Release{}, "", err
	}
	want, err := ReleaseTargets(rel, releaseJSON)
	if err != nil {
		return updatefeed.Release{}, "", err
	}
	for path, file := range want {
		got, ok := targets.Signed.Targets[path]
		if !ok || !sameTarget(file, got) {
			return updatefeed.Release{}, "", fmt.Errorf("%w: %s in the targets does not match the release file", ErrAppendOnly, path)
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "release %s (%s, %s), upgrade from %q, schema floor %q, contract %t\n", rel.Version, rel.Channel, rel.Kind, rel.RequiresFrom, rel.SchemaFloor, rel.Contract)
	fmt.Fprintf(&out, "security %s %s\n", rel.Security.Severity, strings.Join(rel.Security.Advisories, ","))
	fmt.Fprintf(&out, "image %s@%s\n", rel.Image.Repository, rel.Image.IndexDigest)
	for _, a := range rel.Artifacts {
		fmt.Fprintf(&out, "artifact %s %s/%s %s %d\n", a.Component, a.Os, a.Arch, a.Sha256, a.Size)
	}
	for _, a := range rel.Actions {
		fmt.Fprintf(&out, "action %s %s\n", a.Key, a.Url)
	}
	return rel, out.String(), nil
}

func FinalRoot(root []byte, dir string) ([]byte, error) {
	chain, err := RootChain(root, dir)
	if err != nil || len(chain) == 1 {
		return root, err
	}
	return ReadMeta(dir, VersionedName(chain[len(chain)-1].Signed.Version, "root"))
}

func PreviousTargets(dir string, root []byte) ([]byte, error) {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	chain, err := RootChain(root, dir)
	if err != nil {
		return nil, err
	}
	version, err := Latest(dir, "targets")
	if err != nil || version == 0 {
		return nil, err
	}
	_, data, err := latestTargets(dir, chain)
	return data, err
}

func TargetsSizeWarning(data []byte) string {
	if len(data) < updatefeed.MaxTargetsBytes*7/10 {
		return ""
	}
	return fmt.Sprintf("the targets file is %d bytes, which is over 70%% of the client limit of %d", len(data), updatefeed.MaxTargetsBytes)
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
