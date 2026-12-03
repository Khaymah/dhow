package docsmd

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

type Link struct {
	Line   int
	Target string
}

type Page struct {
	Headings map[int]int
	Slugs    map[string]bool
	Blocks   []string
	Tables   []int
	Links    []Link
	First    string
}

type Slugger struct {
	counts map[string]int
}

var (
	headingLine = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	inlineCode  = regexp.MustCompile("`+[^`]*`+")
	linkPattern = regexp.MustCompile(`!?\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
)

func IsFence(line string) bool {
	trimmed := strings.TrimLeft(line, " ")
	return strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
}

func SlugOf(heading string) string {
	text := linkPattern.ReplaceAllString(heading, "$1")
	text = strings.ToLower(strings.ReplaceAll(text, "`", ""))
	var out strings.Builder
	for _, r := range text {
		switch {
		case r == ' ':
			out.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
			out.WriteRune(r)
		}
	}
	return out.String()
}

func NewSlugger() *Slugger {
	return &Slugger{counts: map[string]int{}}
}

func (s *Slugger) Next(heading string) string {
	base := SlugOf(heading)
	slug := base
	if n := s.counts[base]; n > 0 {
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	s.counts[base]++
	return slug
}

func Parse(text string) Page {
	p := Page{Headings: map[int]int{}, Slugs: map[string]bool{}}
	slugger := NewSlugger()
	lines := strings.Split(text, "\n")
	if len(lines) > 0 {
		p.First = lines[0]
	}
	var block []string
	inTable := false
	for i, line := range lines {
		if block != nil {
			block = append(block, line)
			if IsFence(line) && strings.Trim(strings.TrimSpace(line), "`~") == "" {
				p.Blocks = append(p.Blocks, strings.Join(block, "\n"))
				block = nil
			}
			continue
		}
		if IsFence(line) {
			block = []string{line}
			inTable = false
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "|") {
			if !inTable {
				p.Tables = append(p.Tables, 0)
				inTable = true
			}
			p.Tables[len(p.Tables)-1]++
		} else {
			inTable = false
		}
		if m := headingLine.FindStringSubmatch(line); m != nil {
			p.Headings[len(m[1])]++
			p.Slugs[slugger.Next(m[2])] = true
		}
		for _, m := range linkPattern.FindAllStringSubmatch(inlineCode.ReplaceAllString(line, ""), -1) {
			p.Links = append(p.Links, Link{Line: i + 1, Target: m[2]})
		}
	}
	if block != nil {
		p.Blocks = append(p.Blocks, strings.Join(block, "\n"))
	}
	return p
}
