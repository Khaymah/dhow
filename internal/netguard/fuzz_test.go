package netguard

import (
	"net/netip"
	"testing"
)

func fuzzAddr(raw []byte) netip.Addr {
	switch len(raw) {
	case 4:
		return netip.AddrFrom4([4]byte(raw))
	case 16:
		return netip.AddrFrom16([16]byte(raw))
	}
	return netip.Addr{}
}

func FuzzParseCIDRs(f *testing.F) {
	for _, s := range []string{
		"10.0.0.0/8",
		"10.20.0.0/16, 192.168.0.0/16\n172.16.0.0/12",
		"fd00::/8",
		"127.0.0.0/8",
		"169.254.0.0/16",
		"::ffff:10.0.0.0/104",
		"10.0.0.1/8",
		"0.0.0.0/0",
		"2002::/16 64:ff9b::/96",
		"10.0.0.0/8,,,  ",
		"not-a-range",
		"١٠.٠.٠.٠/٨",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, list string) {
		prefixes, err := ParseCIDRs(list)
		if err != nil {
			if prefixes != nil {
				t.Fatal("ParseCIDRs returned ranges together with an error")
			}
			return
		}
		if len(prefixes) > maxAllowed {
			t.Fatalf("%d ranges past the limit of %d", len(prefixes), maxAllowed)
		}
		for _, p := range prefixes {
			if p != p.Masked() || !p.IsValid() {
				t.Fatalf("a range that is not in canonical form was accepted: %s", p)
			}
			for _, never := range NeverAllowed() {
				if p.Overlaps(never) {
					t.Fatalf("%s overlaps the never-allowed range %s", p, never)
				}
			}
		}
	})
}

func FuzzPolicyDenial(f *testing.F) {
	f.Add("10.0.0.0/8", []byte{10, 1, 2, 3})
	f.Add("10.0.0.0/8", []byte{169, 254, 169, 254})
	f.Add("10.0.0.0/8", []byte{127, 0, 0, 1})
	f.Add("fd00::/8", []byte{0xfd, 0xec, 0x20, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x54})
	f.Add("::/1", []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 127, 0, 0, 1})
	f.Add("2000::/3", []byte{0x20, 0x02, 0x7f, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Add("2000::/3", []byte{0x00, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0, 169, 254, 169, 254})
	f.Fuzz(func(t *testing.T, list string, raw []byte) {
		allowed, err := ParseCIDRs(list)
		if err != nil {
			return
		}
		addr := fuzzAddr(raw)
		p := Policy{Allowed: allowed}
		denial := p.Denial(addr)
		if (p.Check(addr) == nil) != (denial == "") {
			t.Fatalf("Check and Denial disagree for %s", addr)
		}
		if !addr.IsValid() {
			if denial == "" {
				t.Fatal("an invalid address was let through")
			}
			return
		}
		inner := append([]netip.Addr{addr.Unmap().WithZone("")}, EmbeddedIPv4(addr.Unmap().WithZone(""))...)
		for _, a := range inner {
			for _, m := range MetadataAddrs() {
				if a == m && denial != ReasonMetadata {
					t.Fatalf("the metadata address %s inside %s was not refused as metadata: %q", m, addr, denial)
				}
			}
			for _, never := range NeverAllowed() {
				if never.Contains(a) && denial == "" {
					t.Fatalf("%s (inside %s) is in the never-allowed range %s but was let through", a, addr, never)
				}
			}
		}
	})
}
