package hostname

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func FuzzCheck(f *testing.F) {
	for _, s := range []string{
		"example.com",
		"a-b.example.com",
		"xn--mgbh0fb.example",
		"localhost",
		"127.0.0.1",
		"[::1]",
		"0x7f.1",
		"2130706433",
		"1.2.3.4.",
		"a..b",
		"-a.example",
		"a-.example",
		"Example.COM",
		"مثال.com",
		"a\x00.example",
		"a.example.\n",
		strings.Repeat("a", 64) + ".com",
		strings.Repeat("a.", 127) + "a",
		strings.Repeat("a.", 130),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, host string) {
		err := Check(host)
		if err != nil {
			if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrIP) {
				t.Fatalf("an unexpected error: %v", err)
			}
			return
		}
		if len(host) == 0 || len(host) > MaxLength {
			t.Fatalf("a host of %d bytes was accepted", len(host))
		}
		if _, perr := netip.ParseAddr(strings.Trim(host, "[]")); perr == nil {
			t.Fatalf("an IP address was accepted as a host: %q", host)
		}
		if host != strings.ToLower(host) || strings.ContainsAny(host, "\x00 \t\r\n/\\:@?#[]%_") {
			t.Fatalf("a host with characters outside lowercase ASCII labels was accepted: %q", host)
		}
		for _, label := range strings.Split(host, ".") {
			if label == "" || len(label) > maxLabelLength || label[0] == '-' || label[len(label)-1] == '-' {
				t.Fatalf("a bad label was accepted in %q", host)
			}
		}
		last := host[strings.LastIndexByte(host, '.')+1:]
		if allDigits(last) || strings.HasPrefix(last, "0x") {
			t.Fatalf("a host that a resolver reads as a number was accepted: %q", host)
		}
	})
}
