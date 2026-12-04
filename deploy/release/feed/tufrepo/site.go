package tufrepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	UpdatesDir  = "updates"
	keepVersion = 3
)

var (
	ErrSite     = errors.New("the site cannot be assembled")
	ErrReserved = errors.New("the documentation uses the reserved updates path")
)

type SiteOptions struct {
	Docs string
	Meta string
	Out  string
	Root []byte
	Now  time.Time
}

type SiteReport struct {
	DocsFiles    int
	MetaFiles    []string
	Skipped      []string
	MetaExpired  bool
	MetaIncluded bool
}

func Assemble(ctx context.Context, o SiteOptions) (SiteReport, error) {
	var report SiteReport
	if err := emptyDir(o.Out); err != nil {
		return report, err
	}
	if _, err := os.Stat(filepath.Join(o.Docs, UpdatesDir)); err == nil {
		return report, ErrReserved
	}
	count, err := copyTree(o.Docs, o.Out)
	if err != nil {
		return report, err
	}
	report.DocsFiles = count
	if o.Meta == "" {
		return report, nil
	}
	result, expired, err := verifyForSite(ctx, o.Meta, o.Root, o.Now)
	if err != nil {
		return report, fmt.Errorf("%w: the metadata does not verify: %w", ErrSite, err)
	}
	report.MetaExpired = expired
	selected, skipped, err := selectMeta(o.Meta, result.State)
	if err != nil {
		return report, err
	}
	report.Skipped = skipped
	for _, name := range selected {
		if err := copyFile(filepath.Join(o.Meta, name), filepath.Join(o.Out, UpdatesDir, name)); err != nil {
			return report, err
		}
	}
	report.MetaFiles = selected
	report.MetaIncluded = true
	return report, nil
}

func verifyForSite(ctx context.Context, dir string, root []byte, now time.Time) (updatefeed.Result, bool, error) {
	result, err := Verify(ctx, DirSource{Dir: dir}, root, now)
	if err == nil || !errors.Is(err, updatefeed.ErrExpired) {
		return result, false, err
	}
	clock, ok := earliestExpiry(dir)
	if !ok {
		return updatefeed.Result{}, false, err
	}
	result, err = Verify(ctx, DirSource{Dir: dir}, root, clock.Add(-time.Second))
	return result, true, err
}

func earliestExpiry(dir string) (time.Time, bool) {
	data, err := ReadMeta(dir, TimestampFile)
	if err != nil {
		return time.Time{}, false
	}
	earliest, ok := declaredExpiry(data)
	if !ok {
		return time.Time{}, false
	}
	for _, role := range []string{"snapshot", "targets"} {
		versions, err := Versions(dir, role)
		if err != nil {
			return time.Time{}, false
		}
		for i := len(versions) - 1; i >= 0; i-- {
			body, err := ReadMeta(dir, VersionedName(versions[i], role))
			if err != nil {
				continue
			}
			if expires, ok := declaredExpiry(body); ok {
				if expires.Before(earliest) {
					earliest = expires
				}
				break
			}
		}
	}
	return earliest, true
}

func declaredExpiry(data []byte) (time.Time, bool) {
	var outer map[string]json.RawMessage
	if json.Unmarshal(data, &outer) != nil {
		return time.Time{}, false
	}
	var signed map[string]json.RawMessage
	if json.Unmarshal(outer["signed"], &signed) != nil {
		return time.Time{}, false
	}
	var text string
	if json.Unmarshal(signed["expires"], &text) != nil {
		return time.Time{}, false
	}
	expires, err := time.Parse(time.RFC3339, text)
	return expires, err == nil
}

func selectMeta(dir string, state updatefeed.State) ([]string, []string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: read the metadata directory: %w", ErrSite, err)
	}
	var skipped []string
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" || name == ".github" || name == TimestampFile || versionedName.MatchString(name) {
			continue
		}
		skipped = append(skipped, name)
	}
	names := []string{TimestampFile}
	limits := map[string]struct{ newest, keep int64 }{
		"root":     {state.RootVersion, 0},
		"targets":  {state.TargetsVersion, keepVersion},
		"snapshot": {state.SnapshotVersion, keepVersion},
	}
	for role, limit := range limits {
		versions, err := Versions(dir, role)
		if err != nil {
			return nil, nil, err
		}
		var kept []int64
		for _, v := range versions {
			if v <= limit.newest {
				kept = append(kept, v)
			}
		}
		if limit.keep > 0 && int64(len(kept)) > limit.keep {
			kept = kept[int64(len(kept))-limit.keep:]
		}
		for _, v := range kept {
			names = append(names, VersionedName(v, role))
		}
	}
	sort.Strings(names)
	return names, skipped, nil
}

func copyTree(src, dst string) (int, error) {
	count := 0
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, dirPerm)
		case d.Type().IsRegular():
			count++
			return copyFile(path, target)
		default:
			return fmt.Errorf("%w: %s is not a plain file or directory", ErrSite, rel)
		}
	})
	if err != nil {
		return 0, fmt.Errorf("copy the documentation: %w", err)
	}
	return count, nil
}

func copyFile(src, dst string) (err error) {
	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		return fmt.Errorf("create the directory of %s: %w", dst, err)
	}
	in, err := os.Open(src) //nolint:gosec // the source comes from the directory walk of the trusted build output
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm) //nolint:gosec // the destination is inside the output directory the tool created
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	defer func() {
		if cerr := out.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("close %s: %w", dst, cerr)
		}
	}()
	if _, err := io.Copy(out, in); err != nil {
		return fmt.Errorf("copy %s: %w", src, err)
	}
	return nil
}
