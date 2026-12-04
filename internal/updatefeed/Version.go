package updatefeed

import (
	"fmt"
	"strconv"
	"strings"
)

const releaseSuffix = "/" + ReleaseTargetName

type semver struct {
	core [3]uint64
	pre  []string
}

func parseSemver(version string) (semver, bool) {
	m := versionPattern.FindStringSubmatch(version)
	if m == nil {
		return semver{}, false
	}
	var v semver
	for i := range v.core {
		n, err := strconv.ParseUint(m[i+1], 10, 64)
		if err != nil {
			return semver{}, false
		}
		v.core[i] = n
	}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
	}
	return v, true
}

func comparePre(a, b []string) int {
	switch {
	case len(a) == 0 && len(b) == 0:
		return 0
	case len(a) == 0:
		return 1
	case len(b) == 0:
		return -1
	}
	for i := 0; i < len(a) && i < len(b); i++ {
		if c := comparePart(a[i], b[i]); c != 0 {
			return c
		}
	}
	return compareInts(len(a), len(b))
}

func comparePart(a, b string) int {
	an, aerr := strconv.ParseUint(a, 10, 64)
	bn, berr := strconv.ParseUint(b, 10, 64)
	switch {
	case aerr == nil && berr == nil:
		return compareInts(an, bn)
	case aerr == nil:
		return -1
	case berr == nil:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func compareInts[T uint64 | int](a, b T) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func CompareVersions(a, b string) (int, error) {
	left, ok := parseSemver(a)
	if !ok {
		return 0, fmt.Errorf("%w: %q is not a version", ErrMalformed, a)
	}
	right, ok := parseSemver(b)
	if !ok {
		return 0, fmt.Errorf("%w: %q is not a version", ErrMalformed, b)
	}
	for i := range left.core {
		if c := compareInts(left.core[i], right.core[i]); c != 0 {
			return c, nil
		}
	}
	return comparePre(left.pre, right.pre), nil
}

func NewestRelease(targets map[string]Target, channel string) (string, bool) {
	best := ""
	for path := range targets {
		version, ok := strings.CutPrefix(strings.TrimSuffix(path, releaseSuffix), "v")
		if !strings.HasSuffix(path, releaseSuffix) || !ok {
			continue
		}
		pre, valid := prerelease(version)
		if !valid || (channel != ChannelRC && pre != "") {
			continue
		}
		if best == "" {
			best = version
			continue
		}
		if c, err := CompareVersions(version, best); err == nil && c > 0 {
			best = version
		}
	}
	return best, best != ""
}
