package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Khaymah/dhow/deploy/docs-check/docsmd"
)

const repoURL = "https://github.com/Khaymah/dhow/"

var (
	schemeRe     = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*):`)
	safeSchemes  = map[string]bool{"http": true, "https": true, "mailto": true}
	errAbsolute  = errors.New("absolute paths are not allowed")
	errEscapes   = errors.New("points outside the repository")
	errBadAnchor = errors.New("has an invalid anchor")
)

func relHref(from, to string) string {
	rel, err := filepath.Rel(filepath.FromSlash(path.Dir(from)), filepath.FromSlash(to))
	if err != nil {
		return to
	}
	return filepath.ToSlash(rel)
}

func validAnchor(anchor string) bool {
	return !strings.ContainsAny(anchor, " \t\r\n<>\"'\\") && !strings.ContainsFunc(anchor, func(r rune) bool { return r < 32 || r == 127 })
}

func (s *site) resolver(d *doc) resolveFunc {
	return func(target string) (string, error) {
		return s.resolveLink(d, target)
	}
}

func (s *site) resolveLink(d *doc, target string) (string, error) {
	if strings.HasPrefix(target, "/") {
		return "", errAbsolute
	}
	if m := schemeRe.FindStringSubmatch(target); m != nil {
		if !safeSchemes[strings.ToLower(m[1])] {
			return "", fmt.Errorf("the scheme %q is not allowed", m[1])
		}
		return target, nil
	}
	file, anchor, hasAnchor := strings.Cut(target, "#")
	if hasAnchor && !validAnchor(anchor) {
		return "", errBadAnchor
	}
	resolved := d.Rel
	if file != "" {
		resolved = path.Join(path.Dir(d.Rel), file)
	}
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return "", errEscapes
	}
	if t, ok := s.docs[resolved]; ok {
		return s.docHref(d, t, anchor)
	}
	return s.repoHref(resolved, anchor)
}

func (s *site) docHref(from, to *doc, anchor string) (string, error) {
	if anchor != "" && !to.Parsed.Slugs[anchor] {
		return "", fmt.Errorf("#%s is not a heading in %s", anchor, to.Rel)
	}
	fragment := ""
	if anchor != "" {
		fragment = "#" + url.PathEscape(anchor)
	}
	if from == to {
		return fragment, nil
	}
	return relHref(from.Out, to.Out) + fragment, nil
}

func (s *site) repoHref(resolved, anchor string) (string, error) {
	info, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(resolved)))
	if err != nil {
		return "", fmt.Errorf("%s does not exist", resolved)
	}
	kind := "blob"
	if info.IsDir() {
		kind = "tree"
	}
	href := repoURL + kind + "/main/" + resolved
	if anchor == "" {
		return href, nil
	}
	if info.IsDir() || !strings.HasSuffix(resolved, ".md") {
		return "", fmt.Errorf("#%s cannot be checked in %s", anchor, resolved)
	}
	raw, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(resolved)))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", resolved, err)
	}
	if !docsmd.Parse(string(raw)).Slugs[anchor] {
		return "", fmt.Errorf("#%s is not a heading in %s", anchor, resolved)
	}
	return href + "#" + url.PathEscape(anchor), nil
}
