package relgit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var ErrTag = errors.New("not a release tag")

var tagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z][0-9A-Za-z.-]*))?$`)

type Kind string

const (
	KindInitial Kind = "initial"
	KindPatch   Kind = "patch"
	KindMinor   Kind = "minor"
	KindMajor   Kind = "major"
)

type Version struct {
	Major, Minor, Patch uint64
	Pre                 string
}

func ParseTag(tag string) (Version, error) {
	match := tagPattern.FindStringSubmatch(tag)
	if match == nil {
		return Version{}, fmt.Errorf("%w: %q must look like v1.2.3 or v1.2.3-rc.1", ErrTag, tag)
	}
	var parts [3]uint64
	for i := range parts {
		n, err := strconv.ParseUint(match[i+1], 10, 32)
		if err != nil {
			return Version{}, fmt.Errorf("%w: %q has a number that is too large: %w", ErrTag, tag, err)
		}
		parts[i] = n
	}
	return Version{Major: parts[0], Minor: parts[1], Patch: parts[2], Pre: match[4]}, nil
}

func (v Version) String() string {
	text := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		text += "-" + v.Pre
	}
	return text
}

func (v Version) Tag() string { return "v" + v.String() }

func (v Version) Ref() string { return "refs/tags/" + v.Tag() }

func (v Version) Stable() bool { return v.Pre == "" }

func CompareCore(a, b Version) int {
	for _, pair := range [3][2]uint64{{a.Major, b.Major}, {a.Minor, b.Minor}, {a.Patch, b.Patch}} {
		switch {
		case pair[0] < pair[1]:
			return -1
		case pair[0] > pair[1]:
			return 1
		}
	}
	return 0
}

func Previous(tags []Version, v Version) (Version, bool) {
	var best Version
	found := false
	for _, tag := range tags {
		if !tag.Stable() || CompareCore(tag, v) >= 0 {
			continue
		}
		if !found || CompareCore(tag, best) > 0 {
			best, found = tag, true
		}
	}
	return best, found
}

func KindOf(prev Version, hasPrev bool, v Version) Kind {
	switch {
	case !hasPrev:
		return KindInitial
	case v.Major != prev.Major:
		return KindMajor
	case v.Minor != prev.Minor:
		return KindMinor
	default:
		return KindPatch
	}
}

func Git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // An argv with no shell: git, a directory, and refs that ParseTag validated.
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func Tags(ctx context.Context, dir string) ([]Version, error) {
	out, err := Git(ctx, dir, "tag", "--list", "v*")
	if err != nil {
		return nil, err
	}
	var tags []Version
	for _, name := range strings.Fields(out) {
		if v, parseErr := ParseTag(name); parseErr == nil {
			tags = append(tags, v)
		}
	}
	return tags, nil
}

var shaPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

func Resolve(ctx context.Context, dir string, v Version, want string) error {
	out, err := Git(ctx, dir, "rev-parse", "--verify", "--end-of-options", v.Ref()+"^{commit}")
	if err != nil {
		return err
	}
	got := strings.TrimSpace(out)
	if want == "" {
		return nil
	}
	if !shaPattern.MatchString(want) {
		return fmt.Errorf("the expected commit %q is not a full SHA-1", want)
	}
	if got != want {
		return fmt.Errorf("the tag %s points at %s, but the run is for %s", v.Tag(), got, want)
	}
	return nil
}
