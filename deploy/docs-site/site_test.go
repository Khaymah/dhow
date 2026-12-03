package main

import (
	"html"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const repoRoot = "../.."

var (
	siteDir     string
	hrefRe      = regexp.MustCompile(`\bhref="([^"]*)"`)
	idRe        = regexp.MustCompile(`\bid="([^"]*)"`)
	assetRe     = regexp.MustCompile(`(?i)(<script|<img|<iframe|<object|<embed|<video|<audio|<source|<style|\bsrc=|\bsrcset=|\bstyle=|\bon[a-z]+=)`)
	linkTagRe   = regexp.MustCompile(`(?i)<link\b[^>]*>`)
	switchRe    = regexp.MustCompile(`class="switch"[^>]*href="([^"]*)"`)
	cssExternal = regexp.MustCompile(`(?i)(@import|url\()`)
	externalRe  = regexp.MustCompile(`(?i)^([a-z][a-z0-9+.-]*:|//)`)
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "docs-site-test")
	if err != nil {
		os.Exit(1)
	}
	siteDir = dir
	code := 1
	if buildErr := build(repoRoot, siteDir, defaultBase); buildErr == nil {
		code = m.Run()
	} else {
		_, _ = os.Stderr.WriteString(buildErr.Error() + "\n")
	}
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func htmlFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(siteDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".html") {
			rel, relErr := filepath.Rel(siteDir, p)
			files = append(files, filepath.ToSlash(rel))
			return relErr
		}
		return nil
	})
	require.NoError(t, err)
	return files
}

func readOut(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(siteDir, filepath.FromSlash(rel)))
	require.NoError(t, err, rel)
	return string(raw)
}

func markdownKeys(t *testing.T, dir string, skipEnglish bool) []string {
	t.Helper()
	var keys []string
	base := filepath.Join(repoRoot, dir)
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(base, p)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() && skipEnglish && rel == "en" {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(rel, ".md") {
			keys = append(keys, rel)
		}
		return nil
	})
	require.NoError(t, err)
	return keys
}

func TestEveryMarkdownFileHasAPage(t *testing.T) {
	arabic := markdownKeys(t, "docs", true)
	english := markdownKeys(t, "docs/en", false)
	require.NotEmpty(t, arabic)
	assert.Len(t, english, len(arabic))
	for _, key := range arabic {
		assert.FileExists(t, filepath.Join(siteDir, filepath.FromSlash(outPath(langAr, key))), key)
	}
	for _, key := range english {
		assert.FileExists(t, filepath.Join(siteDir, filepath.FromSlash(outPath(langEn, key))), key)
	}
}

func hasID(t *testing.T, file, want string) bool {
	t.Helper()
	for _, id := range idRe.FindAllStringSubmatch(readOut(t, file), -1) {
		if html.UnescapeString(id[1]) == want {
			return true
		}
	}
	return false
}

func TestNoBrokenInternalLinksOrAnchors(t *testing.T) {
	checked := 0
	for _, file := range htmlFiles(t) {
		for _, m := range hrefRe.FindAllStringSubmatch(readOut(t, file), -1) {
			href := html.UnescapeString(m[1])
			if externalRe.MatchString(href) {
				continue
			}
			checked++
			target, fragment, _ := strings.Cut(href, "#")
			resolved := file
			if target != "" {
				resolved = path.Join(path.Dir(file), target)
			}
			if _, err := os.Stat(filepath.Join(siteDir, filepath.FromSlash(resolved))); err != nil {
				t.Errorf("%s links to %s, which was not written", file, href)
				continue
			}
			if fragment == "" || !strings.HasSuffix(resolved, ".html") {
				continue
			}
			want, err := url.PathUnescape(fragment)
			require.NoError(t, err)
			assert.True(t, hasID(t, resolved, want), "%s links to #%s, which is not an id in %s", file, want, resolved)
		}
	}
	assert.Greater(t, checked, 500)
}

func TestNoPageReferencesAnExternalOriginForAssets(t *testing.T) {
	for _, file := range htmlFiles(t) {
		content := readOut(t, file)
		assert.Empty(t, assetRe.FindString(content), "%s loads or runs something other than a stylesheet", file)
		for _, tag := range linkTagRe.FindAllString(content, -1) {
			href := hrefRe.FindStringSubmatch(tag)
			require.NotNil(t, href, tag)
			if strings.Contains(tag, `rel="canonical"`) || strings.Contains(tag, `rel="alternate"`) {
				assert.True(t, strings.HasPrefix(href[1], defaultBase), "%s: %s", file, tag)
				continue
			}
			assert.Contains(t, tag, `rel="stylesheet"`, "%s: %s", file, tag)
			assert.False(t, externalRe.MatchString(href[1]), "%s: %s", file, tag)
		}
		assert.Contains(t, content, "default-src 'none'; style-src 'self'", file)
	}
	assert.False(t, cssExternal.MatchString(readOut(t, cssOut)), "the stylesheet must not import or fetch anything")
}

func TestEachPageLinksItsTwinInTheOtherLanguage(t *testing.T) {
	for _, file := range htmlFiles(t) {
		lang, rest, found := strings.Cut(file, "/")
		if !found {
			continue
		}
		m := switchRe.FindStringSubmatch(readOut(t, file))
		require.NotNil(t, m, file)
		twin := path.Join(path.Dir(file), m[1])
		assert.Equal(t, path.Join(otherLang(lang), rest), twin, file)
		back := switchRe.FindStringSubmatch(readOut(t, twin))
		require.NotNil(t, back, twin)
		assert.Equal(t, file, path.Join(path.Dir(twin), back[1]), twin)
	}
}

func TestDirectionAndLanguage(t *testing.T) {
	for _, file := range htmlFiles(t) {
		content := readOut(t, file)
		switch {
		case strings.HasPrefix(file, "ar/"):
			assert.Contains(t, content, `<html lang="ar" dir="rtl">`, file)
		case strings.HasPrefix(file, "en/"):
			assert.Contains(t, content, `<html lang="en" dir="ltr">`, file)
		}
	}
	assert.Contains(t, readOut(t, "index.html"), `href="ar/index.html"`)
	assert.Contains(t, readOut(t, "index.html"), `href="en/index.html"`)
}

func TestLinksOutsideTheDocsReachTheRepositoryOnGitHub(t *testing.T) {
	assert.Regexp(t, `href="https://github\.com/Khaymah/dhow/blob/main/`, readOut(t, "ar/architecture.html"))
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), outputDirMode))
		require.NoError(t, os.WriteFile(full, []byte(text), outputFileMode))
	}
	return root
}

func TestBuildFailsOnBrokenLinkAnchorAndMissingTwin(t *testing.T) {
	root := writeTree(t, map[string]string{
		"docs/a.md":    "# A\n\n[gone](missing.md) and [bad](b.md#nope) and [js](javascript:alert(1))\n",
		"docs/b.md":    "# B\n",
		"docs/en/a.md": "# A\n",
	})
	err := build(root, t.TempDir(), defaultBase)
	require.Error(t, err)
	for _, want := range []string{
		"missing.md does not exist",
		"#nope is not a heading in docs/b.md",
		`the scheme "javascript" is not allowed`,
		"docs/b.md has no en version",
		"docs/a.md is not in the navigation",
	} {
		assert.Contains(t, err.Error(), want)
	}
}
