package tufrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"
	"github.com/theupdateframework/go-tuf/v2/metadata/trustedmetadata"

	"github.com/Khaymah/dhow/internal/safefile"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	TimestampFile = "timestamp.json"
	maxMetaBytes  = 4 << 20
	filePerm      = 0o644
	dirPerm       = 0o755
)

var (
	versionedName = regexp.MustCompile(`^([1-9][0-9]{0,8})\.(root|targets|snapshot)\.json$`)
	ErrNoMetadata = errors.New("the metadata directory has no such file")
)

type DirSource struct {
	Dir string
}

func (d DirSource) Fetch(_ context.Context, name string, limit int64, _ string) (updatefeed.Document, error) {
	path := filepath.Join(d.Dir, name)
	if filepath.Dir(path) != filepath.Clean(d.Dir) {
		return updatefeed.Document{}, fmt.Errorf("%w: %q is not a metadata file", updatefeed.ErrMalformed, name)
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return updatefeed.Document{}, updatefeed.ErrNotFound
	}
	if err != nil {
		return updatefeed.Document{}, fmt.Errorf("%w: %w", updatefeed.ErrUnreachable, err)
	}
	if info.Size() > limit {
		return updatefeed.Document{}, fmt.Errorf("%w: %s", updatefeed.ErrTooLarge, name)
	}
	body, err := safefile.ReadRegular(path, limit)
	if err != nil {
		return updatefeed.Document{}, fmt.Errorf("%w: %w", updatefeed.ErrUnreachable, err)
	}
	return updatefeed.Document{Body: body}, nil
}

func ReadMeta(dir, name string) ([]byte, error) {
	body, err := safefile.ReadRegular(filepath.Join(dir, name), maxMetaBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNoMetadata, name)
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return body, nil
}

func Versions(dir, role string) ([]int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list the metadata directory: %w", err)
	}
	var out []int64
	for _, entry := range entries {
		m := versionedName.FindStringSubmatch(entry.Name())
		if m == nil || m[2] != role || !entry.Type().IsRegular() {
			continue
		}
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || n > updatefeed.MaxVersion-1 {
			continue
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

func Latest(dir, role string) (int64, error) {
	versions, err := Versions(dir, role)
	if err != nil {
		return 0, err
	}
	if len(versions) == 0 {
		return 0, nil
	}
	return versions[len(versions)-1], nil
}

func VersionedName(version int64, role string) string {
	return strconv.FormatInt(version, 10) + "." + role + ".json"
}

func WriteFile(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".write-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := tmp.Chmod(filePerm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

func Verify(ctx context.Context, source updatefeed.Source, root []byte, now time.Time) (updatefeed.Result, error) {
	client, err := updatefeed.New(updatefeed.Options{
		Root:     root,
		Metadata: source,
		Now:      func() time.Time { return now },
	})
	if err != nil {
		return updatefeed.Result{}, err
	}
	return client.Refresh(ctx, updatefeed.State{})
}

type OverlaySource struct {
	Base  updatefeed.Source
	Extra map[string][]byte
}

func (o OverlaySource) Fetch(ctx context.Context, name string, limit int64, etag string) (updatefeed.Document, error) {
	if body, ok := o.Extra[name]; ok {
		if int64(len(body)) > limit {
			return updatefeed.Document{}, fmt.Errorf("%w: %s", updatefeed.ErrTooLarge, name)
		}
		return updatefeed.Document{Body: body}, nil
	}
	return o.Base.Fetch(ctx, name, limit, etag)
}

func RootChain(root []byte, dir string) ([]*metadata.Metadata[metadata.RootType], error) {
	trusted, err := trustedmetadata.New(root)
	if err != nil {
		return nil, fmt.Errorf("read the trusted root: %w", err)
	}
	chain := []*metadata.Metadata[metadata.RootType]{trusted.Root}
	for range updatefeed.MaxRootRotations {
		data, err := ReadMeta(dir, VersionedName(trusted.Root.Signed.Version+1, "root"))
		if errors.Is(err, ErrNoMetadata) {
			return chain, nil
		}
		if err != nil {
			return nil, err
		}
		if _, err := trusted.UpdateRoot(data); err != nil {
			return nil, fmt.Errorf("the root file %d does not chain from the trusted root: %w", trusted.Root.Signed.Version+1, err)
		}
		chain = append(chain, trusted.Root)
	}
	return nil, fmt.Errorf("more than %d root files in a row", updatefeed.MaxRootRotations)
}
