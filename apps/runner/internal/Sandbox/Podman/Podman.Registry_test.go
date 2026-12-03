package podman

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/Khaymah/dhow/internal/netguard"
)

const digestSuffix = "/app@sha256:0000000000000000000000000000000000000000000000000000000000000000"

func TestThePullChecksTheRegistryHostFirst(t *testing.T) {
	names := map[string][]netip.Addr{
		"registry.example.com": {netip.MustParseAddr("93.184.216.34")},
		"loopback.example.com": {netip.MustParseAddr("127.0.0.1")},
		"meta.example.com":     {netip.MustParseAddr("169.254.169.254")},
		"mixed.example.com":    {netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("10.0.0.7")},
		"mirror.internal":      {netip.MustParseAddr("10.20.1.5")},
		"localhost":            {netip.MustParseAddr("127.0.0.1")},
	}
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if addrs, ok := names[host]; ok {
			return addrs, nil
		}
		return nil, errors.New("no such host")
	}
	allowed := []netip.Prefix{netip.MustParsePrefix("10.20.0.0/16")}
	cases := []struct {
		name    string
		host    string
		allowed []netip.Prefix
		blocked bool
	}{
		{name: "public name", host: "registry.example.com"},
		{name: "public name with port", host: "registry.example.com:5000"},
		{name: "public ip", host: "93.184.216.34"},
		{name: "localhost", host: "localhost", blocked: true},
		{name: "localhost with port", host: "localhost:5000", blocked: true},
		{name: "loopback ip", host: "127.0.0.1:5000", blocked: true},
		{name: "ipv6 loopback", host: "[::1]:5000", blocked: true},
		{name: "mapped loopback", host: "[::ffff:127.0.0.1]:5000", blocked: true},
		{name: "link local", host: "169.254.1.1", blocked: true},
		{name: "metadata ip", host: "169.254.169.254", blocked: true},
		{name: "private ip", host: "10.0.0.5", blocked: true},
		{name: "private 192.168", host: "192.168.1.10:5000", blocked: true},
		{name: "name to loopback", host: "loopback.example.com", blocked: true},
		{name: "name to metadata", host: "meta.example.com", blocked: true},
		{name: "name to mixed answers", host: "mixed.example.com", blocked: true},
		{name: "unresolvable name", host: "nowhere.example.com", blocked: true},
		{name: "private mirror without allow list", host: "mirror.internal", blocked: true},
		{name: "private mirror with allow list", host: "mirror.internal", allowed: allowed},
		{name: "allow list does not open metadata", host: "169.254.169.254", allowed: []netip.Prefix{netip.MustParsePrefix("169.254.0.0/16")}, blocked: true},
		{name: "allow list does not open other ranges", host: "10.30.0.1", allowed: allowed, blocked: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			marker := filepath.Join(dir, "calls")
			script := filepath.Join(dir, "podman")
			body := "#!/bin/sh\necho \"$@\" >> " + marker + "\n"
			if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
			d := &Driver{binary: script, guard: netguard.Dialer{Policy: netguard.Policy{Allowed: c.allowed}, Lookup: lookup}}
			_, _, err := d.pull(context.Background(), c.host+digestSuffix, "")
			_, statErr := os.Stat(marker)
			called := statErr == nil
			if c.blocked {
				if !errors.Is(err, ErrRegistryBlocked) {
					t.Fatalf("got %v, want ErrRegistryBlocked", err)
				}
				if called {
					t.Fatal("podman was called for a blocked registry")
				}
				return
			}
			if errors.Is(err, ErrRegistryBlocked) {
				t.Fatalf("a reachable registry was blocked: %v", err)
			}
			if !called {
				t.Fatal("podman was not called for an allowed registry")
			}
		})
	}
}
