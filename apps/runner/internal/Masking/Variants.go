package masking

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	bitsPerByte  = 8
	bitsPerChar  = 6
	base64Shifts = 3
)

var base64Alphabets = []*base64.Encoding{base64.StdEncoding, base64.URLEncoding}

type collector struct {
	seen  map[string]bool
	plain [][]byte
	b64   [][]byte
}

func (c *collector) add(into *[][]byte, v []byte) {
	if len(v) < MinLength || c.seen[string(v)] {
		return
	}
	c.seen[string(v)] = true
	*into = append(*into, append([]byte(nil), v...))
}

func (c *collector) addPlain(v []byte) { c.add(&c.plain, v) }

func (c *collector) addBase64(v []byte) { c.add(&c.b64, v) }

type variantSet struct {
	plain     [][]byte
	b64       [][]byte
	longPlain [][]byte
	longB64   [][]byte
}

func variantSets(secret []byte) variantSet {
	c := &collector{seen: map[string]bool{}}
	var out variantSet
	forms := encodings
	switch {
	case !utf8.Valid(secret) || bytes.IndexByte(secret, 0) >= 0:
		forms = rawOnly
	case len(secret) > LongSecret:
		forms = rawOnly
		out.longPlain, out.longB64 = longForms(secret)
	}
	forms(secret, c)
	if bytes.ContainsAny(secret, "\r\n") {
		for _, line := range bytes.FieldsFunc(secret, func(r rune) bool { return r == '\n' || r == '\r' }) {
			forms(line, c)
		}
	}
	out.plain, out.b64 = c.plain, c.b64
	return out
}

func longForms(secret []byte) (plain, b64 [][]byte) {
	c := &collector{seen: map[string]bool{string(secret): true}}
	encodings(secret, c)
	return c.plain, c.b64
}

func Variants(secret []byte) [][]byte {
	set := variantSets(secret)
	return append(set.plain, set.b64...)
}

func rawOnly(v []byte, c *collector) { c.addPlain(v) }

func encodings(v []byte, c *collector) {
	if len(v) < MinLength {
		return
	}
	c.addPlain(v)
	for _, enc := range base64Alphabets {
		c.addBase64([]byte(enc.EncodeToString(v)))
		raw := enc.WithPadding(base64.NoPadding)
		c.addBase64([]byte(raw.EncodeToString(v)))
		for shift := range base64Shifts {
			c.addBase64(base64Window(raw, v, shift))
		}
	}
	c.addPlain([]byte(url.QueryEscape(string(v))))
	c.addPlain([]byte(url.PathEscape(string(v))))
	c.addPlain([]byte(hex.EncodeToString(v)))
	c.addPlain([]byte(strings.ToUpper(hex.EncodeToString(v))))
	for _, j := range jsonForms(v) {
		c.addPlain(j)
	}
}

func base64Window(enc *base64.Encoding, v []byte, shift int) []byte {
	buf := make([]byte, shift+len(v))
	copy(buf[shift:], v)
	s := enc.EncodeToString(buf)
	start := (shift*bitsPerByte + bitsPerChar - 1) / bitsPerChar
	end := len(buf) * bitsPerByte / bitsPerChar
	if start >= end {
		return nil
	}
	return []byte(s[start:end])
}

func jsonForms(v []byte) [][]byte {
	var out [][]byte
	var html bytes.Buffer
	if err := json.NewEncoder(&html).Encode(string(v)); err == nil {
		out = append(out, unquote(html.Bytes()))
	}
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(string(v)); err == nil {
		p := unquote(plain.Bytes())
		out = append(out, p, bytes.ReplaceAll(p, []byte("/"), []byte(`\/`)))
	}
	out = append(out, asciiJSON(v))
	return out
}

func unquote(b []byte) []byte {
	b = bytes.TrimSuffix(b, []byte("\n"))
	if len(b) >= 2 && b[0] == '"' && b[len(b)-1] == '"' {
		return b[1 : len(b)-1]
	}
	return b
}

func asciiJSON(v []byte) []byte {
	var b strings.Builder
	for len(v) > 0 {
		r, size := utf8.DecodeRune(v)
		v = v[size:]
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == utf8.RuneError || r > 0x7e:
			writeUnicodeEscape(&b, r)
		default:
			b.WriteRune(r)
		}
	}
	return []byte(b.String())
}

func writeUnicodeEscape(b *strings.Builder, r rune) {
	if r > 0xffff {
		hi, lo := utf16.EncodeRune(r)
		fmt.Fprintf(b, `\u%04x\u%04x`, hi, lo)
		return
	}
	fmt.Fprintf(b, `\u%04x`, r)
}
