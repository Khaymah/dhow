package masking_test

import (
	"bytes"
	"encoding/base64"
	"testing"
	"unicode/utf8"

	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
)

func FuzzMaskerChunkingMatchesOneShot(f *testing.F) {
	f.Add([]byte("s3cr3t-value-that-is-long"), uint8(3), uint16(40), uint16(5), uint8(0))
	f.Add([]byte("another secret with a longer body"), uint8(20), uint16(7), uint16(1), uint8(1))
	f.Fuzz(func(t *testing.T, secret []byte, gap uint8, heldCap, split uint16, mode uint8) {
		if len(secret) < 6 || len(secret) > 128 || !utf8.Valid(secret) || bytes.IndexByte(secret, 0) >= 0 {
			t.Skip()
		}
		m := masking.New()
		if !m.Add(secret) {
			return
		}
		m.SetHeldCap(int(heldCap)%2048 + 8)
		var b bytes.Buffer
		sep := bytes.Repeat([]byte{" \t"[mode&1]}, int(gap)%40)
		for _, c := range []byte(base64.StdEncoding.EncodeToString(secret)) {
			b.WriteByte(c)
			b.Write(sep)
			if mode&2 != 0 {
				b.WriteByte('\n')
			}
		}
		data := b.Bytes()
		want := m.Mask(data)
		if got := streamed(t, m, data, int(split)); !bytes.Equal(got, want) {
			t.Fatalf("chunked output differs from the one-shot output:\n%q\n%q", got, want)
		}
	})
}

func FuzzMaskerWrappedBase64(f *testing.F) {
	f.Add([]byte("s3cr3t-value-that-is-long"), uint8(0), uint8(64), uint8(0), uint16(3))
	f.Add([]byte("another secret with a longer body than one line of base64 output"), uint8(2), uint8(76), uint8(1), uint16(11))
	f.Add([]byte("url+safe/alphabet?"), uint8(1), uint8(9), uint8(3), uint16(1))
	f.Fuzz(func(t *testing.T, secret []byte, prefix, width, mode uint8, split uint16) {
		if len(secret) < 10 || len(secret) > 512 || !utf8.Valid(secret) || bytes.IndexByte(secret, 0) >= 0 {
			t.Skip()
		}
		m := masking.New()
		if !m.Add(secret) {
			return
		}
		enc := base64.StdEncoding
		if mode&2 != 0 {
			enc = base64.URLEncoding
		}
		eol := []string{"\n", "\r\n", " \n", "\n  ", "\n\t", "\n\n"}[int(mode>>2)%6]
		if mode&1 != 0 {
			eol = "\r" + eol
		}
		lead := int(prefix) % 6
		encoded := enc.EncodeToString(append(bytes.Repeat([]byte("u"), lead), secret...))
		region := secretRegion(encoded, lead, len(secret))
		data := wrapAt(encoded, int(width)%80+4, eol)
		out := streamed(t, m, []byte(data), int(split))
		if window, found := leaks(string(out), region); found {
			t.Fatalf("window %q survived in %q", window, out)
		}
	})
}

func FuzzMasker(f *testing.F) {
	f.Add([]byte("s3cr3t-value"), []byte("prefix "), []byte(" suffix"), uint8(0), uint16(3))
	f.Add([]byte("aaaa"), []byte("aaa"), []byte("aaaaaaa"), uint8(2), uint16(1))
	f.Add([]byte("multi\nline\nsecret"), []byte("x"), []byte("\n"), uint8(9), uint16(7))
	f.Add([]byte("\x00\xff\xfe\x01"), []byte{0xff}, []byte{0}, uint8(4), uint16(2))
	f.Fuzz(func(t *testing.T, secret, prefix, suffix []byte, form uint8, split uint16) {
		if len(secret) > 512 || len(prefix) > 4096 || len(suffix) > 4096 || bytes.IndexByte(secret, '*') >= 0 {
			t.Skip()
		}
		m := masking.New()
		if !m.Add(secret) {
			return
		}
		variants := masking.Variants(secret)
		inject := variants[int(form)%len(variants)]
		data := append(append(append([]byte(nil), prefix...), inject...), suffix...)
		data = append(data, secret...)
		out := streamed(t, m, data, int(split))
		for _, v := range variants {
			if bytes.IndexByte(v, '*') >= 0 {
				continue
			}
			if bytes.Contains(out, v) {
				t.Fatalf("variant %q survived in %q", v, out)
			}
		}
		if !bytes.Contains(out, []byte(masking.Replacement)) {
			t.Fatalf("nothing was masked in %q", out)
		}
	})
}

func FuzzMaskerKeepsCleanText(f *testing.F) {
	f.Add([]byte("hello world\n"), []byte("not-in-text"), uint16(5))
	f.Add([]byte("\xe2\x82\xac\n\x00"), []byte("zzzz"), uint16(1))
	f.Fuzz(func(t *testing.T, data, secret []byte, split uint16) {
		if len(data) > 8192 || len(secret) > 256 {
			t.Skip()
		}
		m := masking.New()
		if !m.Add(secret) {
			return
		}
		for _, v := range masking.Variants(secret) {
			if bytes.Contains(data, v) {
				return
			}
		}
		if out := streamed(t, m, data, int(split)); !bytes.Equal(out, data) {
			t.Fatalf("clean text changed: %q became %q", data, out)
		}
	})
}

func streamed(t *testing.T, m *masking.Masker, data []byte, split int) []byte {
	s := m.Stream()
	step := split%17 + 1
	var out []byte
	for len(data) > 0 {
		n := min(step, len(data))
		out = append(out, mustWrite(t, s, data[:n])...)
		if s.Pending() > m.HeldBound() {
			t.Fatalf("held %d bytes, over the bound %d", s.Pending(), m.HeldBound())
		}
		data = data[n:]
		step = step*7%13 + 1
	}
	return append(out, s.Close()...)
}
