package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/Khaymah/dhow/deploy/release/relgit"
)

var notesLocales = []struct {
	Dir      string
	Headings []string
}{
	{"docs/releases", []string{"أهم التغييرات", "إصلاحات أمنية", "إجراءات مطلوبة", "ما سيتوقف لاحقًا"}},
	{"docs/en/releases", []string{"Highlights", "Security fixes", "Actions required", "Deprecations"}},
}

type section struct {
	Heading string
	Body    string
}

func splitSections(text string) []section {
	var sections []section
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(line, "## ") {
			sections = append(sections, section{Heading: strings.TrimSpace(strings.TrimPrefix(line, "## "))})
			continue
		}
		if len(sections) > 0 {
			sections[len(sections)-1].Body += line + "\n"
		}
	}
	return sections
}

func checkNotesText(file string, text string, want []string) []string {
	sections := splitSections(text)
	var failures []string
	got := make([]string, len(sections))
	for i, s := range sections {
		got[i] = s.Heading
		if strings.TrimSpace(s.Body) == "" {
			failures = append(failures, fmt.Sprintf("%s: the section %q is empty", file, s.Heading))
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		failures = append(failures, fmt.Sprintf("%s: the ## headings must be exactly %s in this order, got %s", file, quoteAll(want), quoteAll(got)))
	}
	return failures
}

func quoteAll(items []string) string {
	if len(items) == 0 {
		return "(none)"
	}
	return `"` + strings.Join(items, `", "`) + `"`
}

func checkNotes(ctx context.Context, dir string, to relgit.Version) []string {
	var failures []string
	for _, locale := range notesLocales {
		file := fmt.Sprintf("%s/%d.%d.%d.md", locale.Dir, to.Major, to.Minor, to.Patch)
		text, err := relgit.Git(ctx, dir, "show", "--end-of-options", to.Tag()+":"+file)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s is missing in %s", file, to.Tag()))
			continue
		}
		failures = append(failures, checkNotesText(file, text, locale.Headings)...)
	}
	return failures
}
