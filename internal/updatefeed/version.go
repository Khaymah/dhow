package updatefeed

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

type parsedVersion struct {
	core [3]uint64
	pre  []string
}

func CompareVersions(a, b string) (int, error) {
	left, ok := splitVersion(a)
	if !ok {
		return 0, fmt.Errorf("%w: %q is not a version", ErrMalformed, a)
	}
	right, ok := splitVersion(b)
	if !ok {
		return 0, fmt.Errorf("%w: %q is not a version", ErrMalformed, b)
	}
	for i := range left.core {
		if c := cmp.Compare(left.core[i], right.core[i]); c != 0 {
			return c, nil
		}
	}
	return comparePrerelease(left.pre, right.pre), nil
}

func splitVersion(version string) (parsedVersion, bool) {
	m := versionPattern.FindStringSubmatch(version)
	if m == nil {
		return parsedVersion{}, false
	}
	var out parsedVersion
	for i := range out.core {
		n, err := strconv.ParseUint(m[i+1], 10, 63)
		if err != nil {
			return parsedVersion{}, false
		}
		out.core[i] = n
	}
	if m[4] != "" {
		out.pre = strings.Split(m[4], ".")
		if !validPrerelease(out.pre) {
			return parsedVersion{}, false
		}
	}
	return out, true
}

func validPrerelease(identifiers []string) bool {
	for _, id := range identifiers {
		if id == "" || strings.Trim(id, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-") != "" {
			return false
		}
		if _, err := strconv.ParseUint(id, 10, 64); err == nil && len(id) > 1 && id[0] == '0' {
			return false
		}
	}
	return true
}

func comparePrerelease(a, b []string) int {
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
	return cmp.Compare(len(a), len(b))
}

func comparePart(a, b string) int {
	an, aErr := strconv.ParseUint(a, 10, 63)
	bn, bErr := strconv.ParseUint(b, 10, 63)
	switch {
	case aErr == nil && bErr == nil:
		return cmp.Compare(an, bn)
	case aErr == nil:
		return -1
	case bErr == nil:
		return 1
	}
	return strings.Compare(a, b)
}
