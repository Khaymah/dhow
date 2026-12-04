package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/Khaymah/dhow/deploy/release/relgit"
)

const maxDescription = 200

var (
	subjectPattern = regexp.MustCompile(`^([a-z]+)(?:\([^()]*\))?!?: (.+)$`)
	prPattern      = regexp.MustCompile(`\s*\(#([0-9]{1,9})\)$`)
	repoPattern    = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

var sections = []struct{ Type, Title string }{
	{"feat", "Features"},
	{"fix", "Fixes"},
	{"perf", "Performance"},
	{"security", "Security"},
	{"deprecate", "Deprecations"},
}

type entry struct {
	Type        string
	Description string
	PR          string
}

func parseSubject(subject string) (entry, bool) {
	match := subjectPattern.FindStringSubmatch(strings.TrimSpace(subject))
	if match == nil {
		return entry{}, false
	}
	known := false
	for _, section := range sections {
		known = known || section.Type == match[1]
	}
	if !known {
		return entry{}, false
	}
	description := match[2]
	pr := ""
	if found := prPattern.FindStringSubmatch(description); found != nil {
		pr = found[1]
		description = strings.TrimSuffix(description, found[0])
	}
	if strings.TrimSpace(description) == "" {
		return entry{}, false
	}
	return entry{Type: match[1], Description: description, PR: pr}, true
}

func escape(text string) string {
	var out strings.Builder
	count := 0
	space := false
	for _, r := range text {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && out.Len() > 0 {
			out.WriteByte(' ')
			count++
		}
		space = false
		if count >= maxDescription {
			out.WriteString("...")
			break
		}
		count++
		switch r {
		case '\\', '`', '*', '_', '[', ']', '<', '>', '|', '~', '&', '!':
			out.WriteByte('\\')
			out.WriteRune(r)
		case '@':
			out.WriteString("@\u200b")
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

func collect(ctx context.Context, dir string, from *relgit.Version, to relgit.Version) ([]entry, error) {
	revisions := to.Tag()
	if from != nil {
		revisions = from.Tag() + ".." + to.Tag()
	}
	out, err := relgit.Git(ctx, dir, "log", "--no-merges", "--format=%s%x1e", "--end-of-options", revisions, "--")
	if err != nil {
		return nil, err
	}
	var entries []entry
	for _, subject := range strings.Split(out, "\x1e") {
		if parsed, ok := parseSubject(subject); ok {
			entries = append(entries, parsed)
		}
	}
	return entries, nil
}

func render(entries []entry, repo string, from *relgit.Version, to relgit.Version) string {
	var body strings.Builder
	for _, section := range sections {
		wrote := false
		for _, e := range entries {
			if e.Type != section.Type {
				continue
			}
			if !wrote {
				fmt.Fprintf(&body, "### %s\n\n", section.Title)
				wrote = true
			}
			fmt.Fprintf(&body, "- %s", escape(e.Description))
			if e.PR != "" {
				fmt.Fprintf(&body, " (#%s)", e.PR)
			}
			body.WriteByte('\n')
		}
		if wrote {
			body.WriteByte('\n')
		}
	}
	if len(entries) == 0 {
		body.WriteString("No user-facing changes in this release.\n\n")
	}
	if from != nil {
		fmt.Fprintf(&body, "**Full changelog**: https://github.com/%s/compare/%s...%s\n", repo, from.Tag(), to.Tag())
	} else {
		fmt.Fprintf(&body, "**Full changelog**: https://github.com/%s/commits/%s\n", repo, to.Tag())
	}
	return body.String()
}
