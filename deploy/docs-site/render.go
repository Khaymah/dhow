package main

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/Khaymah/dhow/deploy/docs-check/docsmd"
)

var (
	headingRe  = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	fenceRe    = regexp.MustCompile("^( {0,3})(`{3,}|~{3,})\\s*([A-Za-z0-9_+-]*)")
	listRe     = regexp.MustCompile(`^( {0,3})([-*+]|\d{1,9}[.)])( +|$)(.*)$`)
	tableSepRe = regexp.MustCompile(`^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$`)
	tagRe      = regexp.MustCompile(`<[^>]*>`)
)

type resolveFunc func(target string) (href string, err error)

type renderer struct {
	resolve  resolveFunc
	slugger  *docsmd.Slugger
	problems []string
	title    string
}

func newRenderer(resolve resolveFunc) *renderer {
	return &renderer{resolve: resolve, slugger: docsmd.NewSlugger()}
}

func (r *renderer) problem(format string, args ...any) {
	r.problems = append(r.problems, fmt.Sprintf(format, args...))
}

func (r *renderer) render(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	return r.blocks(lines, false)
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

func isBlank(line string) bool {
	return strings.TrimSpace(line) == ""
}

func isRule(line string) bool {
	compact := strings.ReplaceAll(strings.TrimSpace(line), " ", "")
	if len(compact) < 3 || indentOf(line) > 3 {
		return false
	}
	return strings.Trim(compact, "-") == "" || strings.Trim(compact, "*") == "" || strings.Trim(compact, "_") == ""
}

func isOrdered(marker string) bool {
	return marker[0] >= '0' && marker[0] <= '9'
}

func startsTable(lines []string, i int) bool {
	return i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") && tableSepRe.MatchString(lines[i+1])
}

func interruptsParagraph(lines []string, i int) bool {
	line := lines[i]
	if isBlank(line) || headingRe.MatchString(line) || fenceRe.MatchString(line) || isRule(line) || startsTable(lines, i) {
		return true
	}
	if strings.HasPrefix(strings.TrimLeft(line, " "), ">") {
		return true
	}
	m := listRe.FindStringSubmatch(line)
	if m == nil || m[4] == "" {
		return false
	}
	return !isOrdered(m[2]) || strings.HasPrefix(m[2], "1")
}

func (r *renderer) blocks(lines []string, tight bool) string {
	var out strings.Builder
	for i := 0; i < len(lines); {
		line := lines[i]
		var chunk string
		switch {
		case isBlank(line):
			i++
			continue
		case fenceRe.MatchString(line):
			chunk, i = fencedCode(lines, i)
		case headingRe.MatchString(line):
			chunk, i = r.heading(line), i+1
		case isRule(line):
			chunk, i = "<hr>\n", i+1
		case startsTable(lines, i):
			chunk, i = r.table(lines, i)
		case strings.HasPrefix(strings.TrimLeft(line, " "), ">"):
			chunk, i = r.blockquote(lines, i)
		case listRe.MatchString(line):
			chunk, i = r.list(lines, i)
		default:
			chunk, i = r.paragraph(lines, i, tight)
		}
		out.WriteString(chunk)
	}
	return out.String()
}

func (r *renderer) heading(line string) string {
	m := headingRe.FindStringSubmatch(line)
	level := len(m[1])
	id := r.slugger.Next(m[2])
	inner := r.inline(m[2])
	if level == 1 && r.title == "" {
		r.title = plainText(inner)
	}
	return fmt.Sprintf("<h%d id=\"%s\">%s</h%d>\n", level, html.EscapeString(id), inner, level)
}

func plainText(inlineHTML string) string {
	return strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(inlineHTML, "")))
}

func fencedCode(lines []string, start int) (string, int) {
	m := fenceRe.FindStringSubmatch(lines[start])
	indent, fence, lang := len(m[1]), m[2], m[3]
	var body []string
	i := start + 1
	for ; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
			i++
			break
		}
		body = append(body, strings.TrimPrefix(lines[i], strings.Repeat(" ", min(indent, indentOf(lines[i])))))
	}
	class := ""
	if lang != "" {
		class = fmt.Sprintf(" class=\"language-%s\"", html.EscapeString(lang))
	}
	return fmt.Sprintf("<pre dir=\"ltr\"><code%s>%s</code></pre>\n", class, html.EscapeString(strings.Join(body, "\n"))), i
}

func (r *renderer) paragraph(lines []string, start int, tight bool) (string, int) {
	parts := []string{strings.TrimSpace(lines[start])}
	i := start + 1
	for i < len(lines) && !interruptsParagraph(lines, i) {
		parts = append(parts, strings.TrimSpace(lines[i]))
		i++
	}
	body := r.inline(strings.Join(parts, "\n"))
	if tight {
		return body + "\n", i
	}
	return "<p>" + body + "</p>\n", i
}

func (r *renderer) blockquote(lines []string, start int) (string, int) {
	var inner []string
	i := start
	for ; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " ")
		if !strings.HasPrefix(trimmed, ">") {
			if isBlank(lines[i]) || interruptsParagraph(lines, i) || len(inner) == 0 {
				break
			}
			inner = append(inner, trimmed)
			continue
		}
		inner = append(inner, strings.TrimPrefix(strings.TrimPrefix(trimmed, ">"), " "))
	}
	return "<blockquote>\n" + r.blocks(inner, false) + "</blockquote>\n", i
}

func splitCells(line string) []string {
	trimmed := strings.TrimSpace(line)
	var cells []string
	var cur strings.Builder
	inCode := false
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		switch {
		case c == '\\' && i+1 < len(trimmed) && trimmed[i+1] == '|':
			cur.WriteString("\\|")
			i++
		case c == '`':
			inCode = !inCode
			cur.WriteByte(c)
		case c == '|' && !inCode:
			cells = append(cells, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	cells = append(cells, cur.String())
	if strings.HasPrefix(trimmed, "|") {
		cells = cells[1:]
	}
	if strings.HasSuffix(trimmed, "|") && !strings.HasSuffix(trimmed, "\\|") && len(cells) > 0 {
		cells = cells[:len(cells)-1]
	}
	return cells
}

func (r *renderer) tableRow(line, tag string) string {
	var b strings.Builder
	b.WriteString("<tr>")
	for _, cell := range splitCells(line) {
		fmt.Fprintf(&b, "<%s>%s</%s>", tag, r.inline(strings.ReplaceAll(strings.TrimSpace(cell), "\\|", "|")), tag)
	}
	b.WriteString("</tr>\n")
	return b.String()
}

func (r *renderer) table(lines []string, start int) (string, int) {
	var b strings.Builder
	b.WriteString("<div class=\"table-wrap\"><table>\n<thead>\n")
	b.WriteString(r.tableRow(lines[start], "th"))
	b.WriteString("</thead>\n<tbody>\n")
	i := start + 2
	for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
		b.WriteString(r.tableRow(lines[i], "td"))
	}
	b.WriteString("</tbody>\n</table></div>\n")
	return b.String(), i
}

type listItem struct {
	lines []string
}

func contentIndent(m []string) int {
	spaces := len(m[3])
	if m[4] == "" || spaces > 4 {
		spaces = 1
	}
	return len(m[1]) + len(m[2]) + spaces
}

func nextNonBlank(lines []string, from int) int {
	for from < len(lines) && isBlank(lines[from]) {
		from++
	}
	return from
}

func collectItem(lines []string, start int, indent int, first string) (listItem, int, bool) {
	item := listItem{lines: []string{first}}
	loose := false
	i := start + 1
	for i < len(lines) {
		line := lines[i]
		if isBlank(line) {
			j := nextNonBlank(lines, i)
			if j >= len(lines) || indentOf(lines[j]) < indent {
				break
			}
			for ; i < j; i++ {
				item.lines = append(item.lines, "")
			}
			loose = true
			continue
		}
		if indentOf(line) >= indent {
			item.lines = append(item.lines, line[indent:])
			i++
			continue
		}
		if isBlank(lines[i-1]) || listRe.MatchString(line) || interruptsParagraph(lines, i) {
			break
		}
		item.lines = append(item.lines, strings.TrimSpace(line))
		i++
	}
	return item, i, loose
}

func (r *renderer) list(lines []string, start int) (string, int) {
	first := listRe.FindStringSubmatch(lines[start])
	ordered := isOrdered(first[2])
	var items []listItem
	loose := false
	i := start
	for i < len(lines) {
		m := listRe.FindStringSubmatch(lines[i])
		if m == nil || isOrdered(m[2]) != ordered || isRule(lines[i]) {
			break
		}
		item, next, itemLoose := collectItem(lines, i, contentIndent(m), m[4])
		items = append(items, item)
		loose = loose || itemLoose
		i = next
		if j := nextNonBlank(lines, i); j > i && j < len(lines) {
			if n := listRe.FindStringSubmatch(lines[j]); n != nil && isOrdered(n[2]) == ordered && !isRule(lines[j]) {
				loose = true
				i = j
			}
		}
	}
	tag, attr := "ul", ""
	if ordered {
		tag = "ol"
		if n, err := strconv.Atoi(strings.TrimRight(first[2], ".)")); err == nil && n != 1 {
			attr = fmt.Sprintf(" start=\"%d\"", n)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<%s%s>\n", tag, attr)
	for _, item := range items {
		b.WriteString("<li>" + strings.TrimRight(r.blocks(item.lines, !loose), "\n") + "</li>\n")
	}
	fmt.Fprintf(&b, "</%s>\n", tag)
	return b.String(), i
}
