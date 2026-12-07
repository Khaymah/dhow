package tufrepo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Khaymah/dhow/internal/safefile"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

var targetPath = regexp.MustCompile(`^(v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)/([A-Za-z0-9][A-Za-z0-9._+-]*)$`)

func Tags(targets map[string]updatefeed.Target) []string {
	seen := map[string]bool{}
	for p := range targets {
		if m := targetPath.FindStringSubmatch(p); m != nil {
			seen[m[1]] = true
		}
	}
	tags := make([]string, 0, len(seen))
	for tag := range seen {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	return tags
}

func Compare(targets map[string]updatefeed.Target, sums map[string]map[string]string, releases map[string][]byte) []string {
	var problems []string
	paths := make([]string, 0, len(targets))
	for p := range targets {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	signed := map[string]map[string]string{}
	for _, p := range paths {
		m := targetPath.FindStringSubmatch(p)
		if m == nil {
			problems = append(problems, fmt.Sprintf("%s is not a release path", p))
			continue
		}
		if signed[m[1]] == nil {
			signed[m[1]] = map[string]string{}
		}
		signed[m[1]][m[2]] = targets[p].Sha256
		if m[2] == updatefeed.ReleaseTargetName {
			continue
		}
		listed, ok := sums[m[1]]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s has no verified SHA256SUMS", m[1]))
			continue
		}
		if want, ok := listed[m[2]]; !ok || want != targets[p].Sha256 {
			problems = append(problems, fmt.Sprintf("%s does not match the signed SHA256SUMS of %s", p, m[1]))
		}
	}
	tags := make([]string, 0, len(signed))
	for tag := range signed {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	for _, tag := range tags {
		problems = append(problems, compareRelease(tag, signed[tag], sums[tag], releases[tag])...)
	}
	return problems
}

func compareRelease(tag string, signed, listed map[string]string, releaseJSON []byte) []string {
	problems := listedProblems(tag, signed, listed)
	if releaseJSON == nil {
		return append(problems, fmt.Sprintf("%s has no %s to compare", tag, updatefeed.ReleaseTargetName))
	}
	sum := sha256.Sum256(releaseJSON)
	if want, ok := signed[updatefeed.ReleaseTargetName]; !ok || want != hex.EncodeToString(sum[:]) {
		return append(problems, fmt.Sprintf("%s: the %s that was downloaded is not the signed one", tag, updatefeed.ReleaseTargetName))
	}
	rel, err := updatefeed.ParseRelease(releaseJSON)
	if err != nil {
		return append(problems, fmt.Sprintf("%s: the signed %s is not valid: %v", tag, updatefeed.ReleaseTargetName, err))
	}
	if rel.Image.Repository != updatefeed.DefaultImageRepository {
		problems = append(problems, fmt.Sprintf("%s: the image repository is %s", tag, rel.Image.Repository))
	}
	if "v"+rel.Version != tag {
		problems = append(problems, fmt.Sprintf("%s: the release file says version %s", tag, rel.Version))
	}
	named := map[string]bool{}
	for _, a := range rel.Artifacts {
		named[a.Name] = true
		if want, ok := listed[a.Name]; !ok || want != a.Sha256 {
			problems = append(problems, fmt.Sprintf("%s: the release file names %s with a hash that is not in the signed SHA256SUMS", tag, a.Name))
		}
		if want, ok := signed[a.Name]; !ok || want != a.Sha256 {
			problems = append(problems, fmt.Sprintf("%s: the release file names %s with a hash that is not in the signed targets", tag, a.Name))
		}
	}
	for name := range signed {
		if name != updatefeed.ReleaseTargetName && !named[name] {
			problems = append(problems, fmt.Sprintf("%s: %s is in the signed targets but not in the release file", tag, name))
		}
	}
	return problems
}

func listedProblems(tag string, signed, listed map[string]string) []string {
	var problems []string
	names := make([]string, 0, len(listed))
	for name := range listed {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := signed[name]; !ok {
			problems = append(problems, fmt.Sprintf("%s: %s is in the signed SHA256SUMS but not in the signed targets", tag, name))
		}
	}
	return problems
}

func ReadReleases(dir string, tags []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(tags))
	for _, tag := range tags {
		data, err := safefile.ReadRegular(filepath.Join(dir, tag, updatefeed.ReleaseTargetName), maxSumsBytes)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read the release file of %s: %w", tag, err)
		}
		out[tag] = data
	}
	return out, nil
}

func Images(ctx context.Context, meta, dir string, root []byte, now time.Time) ([]string, error) {
	result, err := Verify(ctx, DirSource{Dir: meta}, root, now)
	if err != nil {
		return nil, fmt.Errorf("the published metadata does not verify: %w", err)
	}
	tags := Tags(result.Targets)
	releases, err := ReadReleases(dir, tags)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, tag := range tags {
		data, ok := releases[tag]
		if !ok {
			return nil, fmt.Errorf("%s has no %s", tag, updatefeed.ReleaseTargetName)
		}
		sum := sha256.Sum256(data)
		if result.Targets[tag+"/"+updatefeed.ReleaseTargetName].Sha256 != hex.EncodeToString(sum[:]) {
			return nil, fmt.Errorf("%s: the %s is not the signed one", tag, updatefeed.ReleaseTargetName)
		}
		rel, err := updatefeed.ParseRelease(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", tag, err)
		}
		if rel.Image.Repository != updatefeed.DefaultImageRepository {
			return nil, fmt.Errorf("%s: the image repository is %s", tag, rel.Image.Repository)
		}
		out = append(out, tag+" "+rel.Image.Repository+"@"+rel.Image.IndexDigest)
	}
	return out, nil
}

func ReadSums(dir string, tags []string) (map[string]map[string]string, error) {
	out := make(map[string]map[string]string, len(tags))
	for _, tag := range tags {
		data, err := safefile.ReadRegular(filepath.Join(dir, tag, SumsFile), maxSumsBytes)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read the checksums of %s: %w", tag, err)
		}
		listed := map[string]string{}
		for _, line := range strings.Split(string(data), "\n") {
			if m := sumsLine.FindStringSubmatch(line); m != nil {
				listed[path.Base(m[2])] = m[1]
			}
		}
		out[tag] = listed
	}
	return out, nil
}

func Monitor(ctx context.Context, meta, sumsDir string, root []byte, now time.Time) ([]string, *Issue, error) {
	result, err := Verify(ctx, DirSource{Dir: meta}, root, now)
	if err != nil {
		return nil, nil, fmt.Errorf("the published metadata does not verify: %w", err)
	}
	sums, err := ReadSums(sumsDir, Tags(result.Targets))
	if err != nil {
		return nil, nil, err
	}
	releases, err := ReadReleases(sumsDir, Tags(result.Targets))
	if err != nil {
		return nil, nil, err
	}
	problems := Compare(result.Targets, sums, releases)
	if len(problems) == 0 {
		return nil, nil, nil
	}
	body := "The signed targets file does not agree with the SHA256SUMS signed by the release workflow:\n\n- " + strings.Join(problems, "\n- ") + "\n\nTreat this as a possible key or signing machine compromise: see docs/security/release-keys.md.\n"
	return problems, &Issue{Title: "The update feed does not match the signed checksums", Body: body}, nil
}
