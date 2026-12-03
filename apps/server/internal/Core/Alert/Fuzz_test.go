package alert_test

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	alert "github.com/Khaymah/dhow/apps/server/internal/Core/Alert"
	i18n "github.com/Khaymah/dhow/apps/server/internal/Core/I18n"
)

func FuzzApproximateIP(f *testing.F) {
	for _, s := range []string{
		"203.0.113.77", "2001:db8:1:2:3:4:5:6", "::ffff:203.0.113.77", "fe80::1%eth0", "::", "0.0.0.0",
		"203.0.113.77/24", " 203.0.113.77", "203.0.113.077", "٢٠٣.٠.١١٣.٧٧", "", "\x00", "1.2.3",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got := alert.ApproximateIP(raw)
		if got == "" {
			return
		}
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			t.Fatalf("an approximation of something that is not an address: %q gave %q", raw, got)
		}
		prefix, err := netip.ParsePrefix(got)
		if err != nil || prefix != prefix.Masked() {
			t.Fatalf("an approximation that is not a masked range: %q", got)
		}
		if !prefix.Contains(addr.Unmap().WithZone("")) {
			t.Fatalf("the range %s does not hold the address %s", prefix, addr)
		}
		if (prefix.Addr().Is4() && prefix.Bits() != 24) || (prefix.Addr().Is6() && prefix.Bits() != 48) {
			t.Fatalf("a range of the wrong width: %s", got)
		}
	})
}

func FuzzAlertMessage(f *testing.F) {
	f.Add("Sara\r\nBcc: x@example.com", "203.0.113.77", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/120.0 Safari/537.36", "password", "ar")
	f.Add("داو {link} {ip}", "2001:db8::1", "curl/8.0", "mfa_reset", "en")
	f.Add("", "", "", "", "")
	f.Add("{name}{change}{time}", "not-an-ip", "\r\nX: y", "{link}", "fr")
	f.Fuzz(func(t *testing.T, name, ip, ua, change, locale string) {
		d := alert.Details{To: "user@example.com", Name: name, Change: change, At: time.Unix(1_800_000_000, 0), IP: ip, UserAgent: ua, Link: "https://dhow.example.com/security"}
		m := alert.Message(i18n.Locale(locale), d)
		if strings.ContainsAny(m.Subject, "\r\n") {
			t.Fatalf("the subject spans lines: %q", m.Subject)
		}
		if m.To != d.To {
			t.Fatalf("the recipient changed: %q", m.To)
		}
		known := []string{"", "Edge", "Opera", "Firefox", "Chrome", "Safari", "curl", "Dhow CLI", "Windows", "Android", "iOS", "iPadOS", "ChromeOS", "macOS", "Linux"}
		label := alert.Browser(ua)
		for _, part := range strings.Split(label, " · ") {
			if !slices.Contains(known, part) {
				t.Fatalf("a browser label that is not one of the known ones: %q", label)
			}
		}
	})
}
