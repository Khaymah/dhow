package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Khaymah/dhow/internal/buildinfo"
)

type Deprecation struct {
	Old       string
	New       string
	Since     string
	RemovedIn string
}

type DeprecationNotice struct {
	Old       string
	New       string
	Since     string
	RemovedIn string
}

var (
	ErrDeprecatedConflict = errors.New("the old and the new name are both set with different values")
	ErrDeprecatedRemoved  = errors.New("the setting was renamed and the old name no longer works")
)

func DeprecatedEnv() []Deprecation { return nil }

func ApplyDeprecations(rules []Deprecation, current string, getenv func(string) string) (func(string) string, []DeprecationNotice, error) {
	renamed := make(map[string]string, len(rules))
	var notices []DeprecationNotice
	var errs []error
	for _, rule := range rules {
		oldValue, newValue := getenv(rule.Old), getenv(rule.New)
		if oldValue == "" {
			continue
		}
		if removed(rule.RemovedIn, current) {
			errs = append(errs, fmt.Errorf("%s: %w: it is now %s", rule.Old, ErrDeprecatedRemoved, rule.New))
			continue
		}
		if newValue != "" && newValue != oldValue {
			errs = append(errs, fmt.Errorf("%s and %s: %w: remove %s", rule.Old, rule.New, ErrDeprecatedConflict, rule.Old))
			continue
		}
		if newValue == "" {
			renamed[rule.New] = oldValue
		}
		notices = append(notices, DeprecationNotice(rule))
	}
	if len(errs) > 0 {
		return getenv, nil, errors.Join(errs...)
	}
	return func(name string) string {
		if value, ok := renamed[name]; ok {
			return value
		}
		return getenv(name)
	}, notices, nil
}

func removed(removedIn, current string) bool {
	if removedIn == "" {
		return false
	}
	target, ok := parseVersion(removedIn)
	if !ok {
		return false
	}
	now, ok := parseVersion(current)
	if !ok {
		return false
	}
	for i := range target {
		if now[i] != target[i] {
			return now[i] > target[i]
		}
	}
	return true
}

func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	core, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), "-")
	parts := strings.Split(core, ".")
	if len(parts) != len(out) {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func applyBuildDeprecations(getenv func(string) string) (func(string) string, []DeprecationNotice, error) {
	return ApplyDeprecations(DeprecatedEnv(), buildinfo.Get().Version, getenv)
}
