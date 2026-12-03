package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/Khaymah/dhow/deploy/docs-check/docsmd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errRefused = errors.New("refused")

func identity(target string) (string, error) {
	if strings.HasPrefix(target, "javascript:") || strings.HasPrefix(target, "data:") {
		return "", errRefused
	}
	return target, nil
}

func renderText(text string) (string, *renderer) {
	r := newRenderer(identity)
	return r.render(text), r
}

func TestRawHTMLIsEscaped(t *testing.T) {
	out, _ := renderText("# T <script>alert(1)</script>\n\nhello <img src=x onerror=alert(1)> `<b>` world\n\n```html\n<script>x</script>\n```\n")
	assert.NotContains(t, out, "<script")
	assert.NotContains(t, out, "<img")
	assert.Contains(t, out, "&lt;script&gt;alert(1)&lt;/script&gt;")
	assert.Contains(t, out, "<code>&lt;b&gt;</code>")
}

func TestUnsafeLinksNeverBecomeAnchors(t *testing.T) {
	out, r := renderText("[a](javascript:alert(1)) [b](data:text/html,x) [c](https://example.com/x?a=\"1\")\n")
	assert.NotContains(t, out, `href="javascript`)
	assert.NotContains(t, out, `href="data`)
	assert.Len(t, r.problems, 2)
	assert.Contains(t, out, `<a href="https://example.com/x?a=&#34;1&#34;" rel="noopener noreferrer">c</a>`)
}

func TestSiteResolverRefusesUnsafeSchemes(t *testing.T) {
	s := newSite(repoRoot, t.TempDir(), defaultBase)
	d := &doc{Rel: "docs/x.md", Out: "ar/x.html"}
	for _, target := range []string{"javascript:alert(1)", "JaVaScRiPt:alert(1)", "data:text/html,x", "vbscript:x", "/etc/passwd", "../../../etc/passwd"} {
		_, err := s.resolveLink(d, target)
		assert.Error(t, err, target)
	}
	href, err := s.resolveLink(d, "mailto:a@example.com")
	require.NoError(t, err)
	assert.Equal(t, "mailto:a@example.com", href)
}

func TestBlocks(t *testing.T) {
	cases := map[string]string{
		"- a\n  - b\n- c\n":                       "<ul>\n<li>a\n<ul>\n<li>b</li>\n</ul></li>\n<li>c</li>\n</ul>\n",
		"3. a\n4. b\n":                            "<ol start=\"3\">\n<li>a</li>\n<li>b</li>\n</ol>\n",
		"| a | b |\n|---|---|\n| `x\\|y` | 2 |\n": "<div class=\"table-wrap\"><table>\n<thead>\n<tr><th>a</th><th>b</th></tr>\n</thead>\n<tbody>\n<tr><td><code>x|y</code></td><td>2</td></tr>\n</tbody>\n</table></div>\n",
		"> quote\n":                              "<blockquote>\n<p>quote</p>\n</blockquote>\n",
		"one\ntwo\n":                              "<p>one\ntwo</p>\n",
		"**bold** and *it* and DHOW_SECRET_KEY\n": "<p><strong>bold</strong> and <em>it</em> and DHOW_SECRET_KEY</p>\n",
		"2 * 3 and a_b_c\n":                       "<p>2 * 3 and a_b_c</p>\n",
		"- a\n\n  ```sh\n  x < y\n  ```\n":       "<ul>\n<li><p>a</p>\n<pre dir=\"ltr\"><code class=\"language-sh\">x &lt; y</code></pre></li>\n</ul>\n",
	}
	for in, want := range cases {
		got, r := renderText(in)
		assert.Equal(t, want, got, in)
		assert.Empty(t, r.problems, in)
	}
}

func TestHeadingIDsMatchTheCheckerSlugs(t *testing.T) {
	text := "# Setup\n\n## Setup\n\n## البدء `السريع` (ADR-0033)\n\n```sh\n# not a heading\n```\n"
	out, r := renderText(text)
	for slug := range docsmd.Parse(text).Slugs {
		assert.Contains(t, out, `id="`+slug+`"`)
	}
	assert.Equal(t, "Setup", r.title)
}

func TestImagesAreRefused(t *testing.T) {
	_, r := renderText("![x](https://example.com/x.png)\n")
	assert.NotEmpty(t, r.problems)
}
