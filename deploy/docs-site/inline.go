package main

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"
)

const punctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

func runeBefore(s string, i int) rune {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return r
}

func runeAt(s string, i int) rune {
	if i >= len(s) {
		return ' '
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return r
}

func backtickRun(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] == '`' {
		n++
	}
	return n
}

func skipCodeSpan(s string, i int) (int, bool) {
	n := backtickRun(s, i)
	for j := i + n; j < len(s); j++ {
		if s[j] != '`' {
			continue
		}
		m := backtickRun(s, j)
		if m == n {
			return j + m, true
		}
		j += m - 1
	}
	return i + n, false
}

func indexOutsideCode(s string, from int, needle string) int {
	for i := from; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case s[i] == '`':
			end, _ := skipCodeSpan(s, i)
			i = end - 1
		case strings.HasPrefix(s[i:], needle):
			return i
		}
	}
	return -1
}

func matchingBracket(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '`':
			end, _ := skipCodeSpan(s, i)
			i = end - 1
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func parseLink(s string, i int) (text, target string, end int, ok bool) {
	closeText := matchingBracket(s, i)
	if closeText < 0 || closeText+1 >= len(s) || s[closeText+1] != '(' {
		return "", "", 0, false
	}
	closeURL := strings.IndexByte(s[closeText+2:], ')')
	if closeURL < 0 {
		return "", "", 0, false
	}
	raw := strings.TrimSpace(s[closeText+2 : closeText+2+closeURL])
	if before, _, found := strings.Cut(raw, ` "`); found {
		raw = before
	}
	if raw == "" || strings.ContainsAny(raw, " \t\n") {
		return "", "", 0, false
	}
	return s[i+1 : closeText], raw, closeText + 2 + closeURL + 1, true
}

func (r *renderer) link(text, target string) string {
	inner := r.inline(text)
	href, err := r.resolve(target)
	if err != nil {
		r.problem("link %q: %v", target, err)
		return inner
	}
	rel := ""
	if strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "http://") {
		rel = " rel=\"noopener noreferrer\""
	}
	return "<a href=\"" + html.EscapeString(href) + "\"" + rel + ">" + inner + "</a>"
}

func (r *renderer) emphasis(s string, i int) (string, int, bool) {
	marker := s[i]
	double := i+1 < len(s) && s[i+1] == marker
	width := 1
	if double {
		width = 2
	}
	delim := strings.Repeat(string(marker), width)
	start := i + width
	if start >= len(s) || unicode.IsSpace(runeAt(s, start)) {
		return "", 0, false
	}
	if marker == '_' && isWordRune(runeBefore(s, i)) && i > 0 {
		return "", 0, false
	}
	for from := start + 1; ; {
		j := indexOutsideCode(s, from, delim)
		if j < 0 {
			return "", 0, false
		}
		closes := !unicode.IsSpace(runeBefore(s, j))
		if marker == '_' {
			closes = closes && !isWordRune(runeAt(s, j+width))
		}
		if !double && j+1 < len(s) && s[j+1] == marker {
			from = j + 2
			continue
		}
		if closes {
			tag := "em"
			if double {
				tag = "strong"
			}
			return "<" + tag + ">" + r.inline(s[start:j]) + "</" + tag + ">", j + width, true
		}
		from = j + width
	}
}

func (r *renderer) inline(s string) string {
	var out strings.Builder
	plain := 0
	flush := func(upTo int) {
		out.WriteString(html.EscapeString(s[plain:upTo]))
	}
	for i := 0; i < len(s); {
		var chunk string
		next := i + 1
		handled := false
		switch s[i] {
		case '\\':
			if i+1 < len(s) && strings.IndexByte(punctuation, s[i+1]) >= 0 {
				flush(i)
				chunk, next, handled = html.EscapeString(s[i+1:i+2]), i+2, true
			}
		case '`':
			end, found := skipCodeSpan(s, i)
			if found {
				n := backtickRun(s, i)
				code := s[i+n : end-n]
				if len(code) > 1 && strings.HasPrefix(code, " ") && strings.HasSuffix(code, " ") && strings.TrimSpace(code) != "" {
					code = code[1 : len(code)-1]
				}
				flush(i)
				chunk, next, handled = "<code>"+html.EscapeString(code)+"</code>", end, true
			} else {
				next = end
			}
		case '!':
			if i+1 < len(s) && s[i+1] == '[' {
				r.problem("images are not supported: %q", s[i:min(len(s), i+40)])
			}
		case '[':
			if text, target, end, ok := parseLink(s, i); ok {
				flush(i)
				chunk, next, handled = r.link(text, target), end, true
			}
		case '*', '_':
			if rendered, end, ok := r.emphasis(s, i); ok {
				flush(i)
				chunk, next, handled = rendered, end, true
			} else if i+1 < len(s) && s[i+1] == s[i] {
				next = i + 2
			}
		}
		if handled {
			out.WriteString(chunk)
			plain = next
		}
		i = next
	}
	flush(len(s))
	return out.String()
}
