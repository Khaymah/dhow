package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Khaymah/dhow/deploy/docs-check/docsmd"
)

const (
	docsDir    = "docs"
	englishDir = "docs/en"
	langAr     = "ar"
	langEn     = "en"
)

var switchLine = regexp.MustCompile(`^\[(?:English|العربية)\]\([^)]+\)\s*$`)

type doc struct {
	Rel    string
	Key    string
	Lang   string
	Text   string
	Parsed docsmd.Page
	Out    string
	Title  string
	Body   string
}

type site struct {
	root     string
	outDir   string
	base     string
	docs     map[string]*doc
	problems []string
}

func outPath(lang, key string) string {
	name := strings.TrimSuffix(key, ".md") + ".html"
	if path.Base(key) == "README.md" {
		name = path.Join(path.Dir(key), "index.html")
	}
	return path.Join(lang, name)
}

func (s *site) docFor(lang, key string) *doc {
	if lang == langEn {
		return s.docs[englishDir+"/"+key]
	}
	return s.docs[docsDir+"/"+key]
}

func (s *site) load() error {
	base := filepath.Join(s.root, docsDir)
	return filepath.WalkDir(base, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		rel, err := filepath.Rel(s.root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(p) //nolint:gosec // The path comes from walking the docs folder of this repository.
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		d := &doc{Rel: rel, Text: string(raw), Lang: langAr, Key: strings.TrimPrefix(rel, docsDir+"/")}
		if strings.HasPrefix(rel, englishDir+"/") {
			d.Lang, d.Key = langEn, strings.TrimPrefix(rel, englishDir+"/")
		}
		d.Parsed = docsmd.Parse(d.Text)
		d.Out = outPath(d.Lang, d.Key)
		s.docs[rel] = d
		return nil
	})
}

func (s *site) problemf(format string, args ...any) {
	s.problems = append(s.problems, fmt.Sprintf(format, args...))
}

func (s *site) checkStructure() {
	outs := map[string]string{}
	for _, d := range s.sorted() {
		if other, taken := outs[d.Out]; taken {
			s.problemf("%s and %s would both be written to %s", d.Rel, other, d.Out)
		}
		outs[d.Out] = d.Rel
		twin := langEn
		if d.Lang == langEn {
			twin = langAr
		}
		if s.docFor(twin, d.Key) == nil {
			s.problemf("%s has no %s version", d.Rel, twin)
		}
	}
}

func (s *site) sorted() []*doc {
	out := make([]*doc, 0, len(s.docs))
	for _, d := range s.docs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out
}

func (s *site) renderAll() {
	for _, d := range s.sorted() {
		text := d.Text
		if first, rest, found := strings.Cut(text, "\n"); found && switchLine.MatchString(first) {
			text = rest
		}
		r := newRenderer(s.resolver(d))
		d.Body = r.render(text)
		d.Title = r.title
		if d.Title == "" {
			s.problemf("%s has no level-1 heading", d.Rel)
		}
		for _, p := range r.problems {
			s.problemf("%s: %s", d.Rel, p)
		}
	}
}

type navItem struct {
	Title   string
	Href    string
	Current bool
}

type navSection struct {
	Title string
	Items []navItem
}

func (s *site) groupKeys(group navGroup) []string {
	var keys []string
	for _, entry := range group.Pages {
		if !strings.HasSuffix(entry, "/") {
			keys = append(keys, entry)
			continue
		}
		var found []string
		for _, d := range s.docs {
			if d.Lang == langAr && strings.HasPrefix(d.Key, entry) {
				found = append(found, d.Key)
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(found)))
		keys = append(keys, found...)
	}
	return keys
}

func (s *site) checkNav() {
	placed := map[string]bool{}
	for _, group := range navGroups {
		for _, key := range s.groupKeys(group) {
			if s.docFor(langAr, key) == nil {
				s.problemf("the navigation lists %s, which is not a page", key)
			}
			if placed[key] {
				s.problemf("the navigation lists %s twice", key)
			}
			placed[key] = true
		}
	}
	for _, d := range s.sorted() {
		if d.Lang == langAr && !placed[d.Key] {
			s.problemf("%s is not in the navigation: add it to navGroups in nav.go", d.Rel)
		}
	}
}

func (s *site) navFor(lang, currentOut string) []navSection {
	var sections []navSection
	for _, group := range navGroups {
		title := group.Ar
		if lang == langEn {
			title = group.En
		}
		section := navSection{Title: title}
		for _, key := range s.groupKeys(group) {
			d := s.docFor(lang, key)
			if d == nil {
				continue
			}
			section.Items = append(section.Items, navItem{Title: d.Title, Href: relHref(currentOut, d.Out), Current: d.Out == currentOut})
		}
		sections = append(sections, section)
	}
	return sections
}

func newSite(root, outDir, base string) *site {
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return &site{root: root, outDir: outDir, base: base, docs: map[string]*doc{}}
}

func (s *site) err() error {
	if len(s.problems) == 0 {
		return nil
	}
	sort.Strings(s.problems)
	return errors.New(strings.Join(s.problems, "\n"))
}
