package tufrepo

import (
	"context"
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

func Compare(targets map[string]updatefeed.Target, sums map[string]map[string]string) []string {
	var problems []string
	paths := make([]string, 0, len(targets))
	for p := range targets {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		m := targetPath.FindStringSubmatch(p)
		if m == nil {
			problems = append(problems, fmt.Sprintf("%s is not a release path", p))
			continue
		}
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
	return problems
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
	problems := Compare(result.Targets, sums)
	if len(problems) == 0 {
		return nil, nil, nil
	}
	body := "The signed targets file does not agree with the SHA256SUMS signed by the release workflow:\n\n- " + strings.Join(problems, "\n- ") + "\n\nTreat this as a possible key or signing machine compromise: see docs/security/release-keys.md.\n"
	return problems, &Issue{Title: "The update feed does not match the signed checksums", Body: body}, nil
}
