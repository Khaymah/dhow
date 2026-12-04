package tufrepo

import (
	"context"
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
	selected, skipped, err := selectMeta(o.Meta)
	if err != nil {
		return report, err
	}
	report.Skipped = skipped
	if _, err := Verify(ctx, DirSource{Dir: o.Meta}, o.Root, o.Now); err != nil {
		if !errors.Is(err, updatefeed.ErrExpired) {
			return report, fmt.Errorf("%w: the metadata does not verify: %w", ErrSite, err)
		}
		report.MetaExpired = true
	}
	for _, name := range selected {
		if err := copyFile(filepath.Join(o.Meta, name), filepath.Join(o.Out, UpdatesDir, name)); err != nil {
			return report, err
		}
	}
	report.MetaFiles = selected
	report.MetaIncluded = true
	return report, nil
}

func selectMeta(dir string) ([]string, []string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: read the metadata directory: %w", ErrSite, err)
	}
	keep := map[string]bool{}
	var skipped []string
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" || name == ".github" {
			continue
		}
		if name == TimestampFile && entry.Type().IsRegular() {
			keep[name] = true
			continue
		}
		if versionedName.MatchString(name) && entry.Type().IsRegular() {
			continue
		}
		skipped = append(skipped, name)
	}
	if !keep[TimestampFile] {
		return nil, nil, fmt.Errorf("%w: the metadata has no %s", ErrSite, TimestampFile)
	}
	names := []string{TimestampFile}
	for role, limit := range map[string]int{"root": 0, "targets": keepVersion, "snapshot": keepVersion} {
		versions, err := Versions(dir, role)
		if err != nil {
			return nil, nil, err
		}
		if limit > 0 && len(versions) > limit {
			versions = versions[len(versions)-limit:]
		}
		for _, v := range versions {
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
