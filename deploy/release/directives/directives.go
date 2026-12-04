package directives

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var ErrDirective = errors.New("bad dhow directive")

var (
	rePhase    = regexp.MustCompile(`(?i)^--\s*dhow:phase\s+(\S+)\s*$`)
	reFloor    = regexp.MustCompile(`(?i)^--\s*dhow:floor\s+(\S+)\s*$`)
	reBackfill = regexp.MustCompile(`(?i)^--\s*dhow:backfill\s+small\s*$`)
	reAny      = regexp.MustCompile(`(?i)^--\s*dhow:`)
	reUp       = regexp.MustCompile(`(?i)^--\s*\+goose\s+Up\b`)
)

type Result struct {
	Phases []string
	Floors []string
}

func Parse(text string) (Result, error) {
	var out Result
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if reUp.MatchString(line) {
			break
		}
		trimmed := strings.TrimSpace(line)
		if !reAny.MatchString(trimmed) {
			continue
		}
		switch {
		case rePhase.MatchString(trimmed):
			out.Phases = append(out.Phases, strings.ToLower(rePhase.FindStringSubmatch(trimmed)[1]))
		case reFloor.MatchString(trimmed):
			out.Floors = append(out.Floors, reFloor.FindStringSubmatch(trimmed)[1])
		case reBackfill.MatchString(trimmed):
		default:
			return Result{}, fmt.Errorf("%w: %q", ErrDirective, trimmed)
		}
	}
	return out, nil
}
