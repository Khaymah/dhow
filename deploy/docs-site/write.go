package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"html"
	"html/template"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	outputDirMode  = 0o755
	outputFileMode = 0o644
	homeOut        = "index.html"
	cssOut         = "style.css"
)

var (
	//go:embed page.html
	pageSource string
	//go:embed landing.html
	landingSource string
	//go:embed style.css
	styleSource string

	pageTemplate    = template.Must(template.New("page").Parse(pageSource))
	landingTemplate = template.Must(template.New("landing").Parse(landingSource))
)

type pageData struct {
	L            langLabels
	Title        string
	Body         template.HTML
	Nav          []navSection
	CSSHref      string
	HomeHref     string
	SwitchHref   string
	AltLang      string
	Canonical    string
	AltCanonical string
	SourceHref   string
}

func otherLang(lang string) string {
	if lang == langEn {
		return langAr
	}
	return langEn
}

func (s *site) pageData(lang, out, title string, body string) pageData {
	alt := otherLang(lang)
	altOut := path.Join(alt, strings.TrimPrefix(out, lang+"/"))
	return pageData{
		L:            labelsByLang[lang],
		Title:        title,
		Body:         template.HTML(body), //nolint:gosec // The renderer escapes every text node and attribute it writes.
		Nav:          s.navFor(lang, out),
		CSSHref:      relHref(out, cssOut),
		HomeHref:     relHref(out, path.Join(lang, homeOut)),
		SwitchHref:   relHref(out, altOut),
		AltLang:      alt,
		Canonical:    s.base + out,
		AltCanonical: s.base + altOut,
	}
}

func (s *site) homeBody(lang string) string {
	var b strings.Builder
	l := labelsByLang[lang]
	fmt.Fprintf(&b, "<h1>%s</h1>\n<p>%s</p>\n", html.EscapeString(l.SiteName), html.EscapeString(l.HomeIntro))
	out := path.Join(lang, homeOut)
	for _, section := range s.navFor(lang, out) {
		fmt.Fprintf(&b, "<h2>%s</h2>\n<ul>\n", html.EscapeString(section.Title))
		for _, item := range section.Items {
			fmt.Fprintf(&b, "<li><a href=\"%s\">%s</a></li>\n", html.EscapeString(item.Href), html.EscapeString(item.Title))
		}
		b.WriteString("</ul>\n")
	}
	return b.String()
}

func (s *site) writeFile(out string, content []byte) error {
	target := filepath.Join(s.outDir, filepath.FromSlash(out))
	if err := os.MkdirAll(filepath.Dir(target), outputDirMode); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(target), err)
	}
	if err := os.WriteFile(target, content, outputFileMode); err != nil {
		return fmt.Errorf("write %s: %w", target, err)
	}
	return nil
}

func (s *site) writePage(data pageData, out string) error {
	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, data); err != nil {
		return fmt.Errorf("render %s: %w", out, err)
	}
	return s.writeFile(out, buf.Bytes())
}

func (s *site) write() error {
	for _, d := range s.sorted() {
		data := s.pageData(d.Lang, d.Out, d.Title, d.Body)
		data.SourceHref = repoURL + "blob/main/" + d.Rel
		if err := s.writePage(data, d.Out); err != nil {
			return err
		}
	}
	for _, lang := range []string{langAr, langEn} {
		out := path.Join(lang, homeOut)
		data := s.pageData(lang, out, labelsByLang[lang].SiteName, s.homeBody(lang))
		if err := s.writePage(data, out); err != nil {
			return err
		}
	}
	var landing bytes.Buffer
	if err := landingTemplate.Execute(&landing, map[string]any{"Ar": labelsByLang[langAr], "En": labelsByLang[langEn]}); err != nil {
		return fmt.Errorf("render landing page: %w", err)
	}
	if err := s.writeFile(homeOut, landing.Bytes()); err != nil {
		return err
	}
	return s.writeFile(cssOut, []byte(styleSource))
}
