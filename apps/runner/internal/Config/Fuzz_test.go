package config_test

import (
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
)

func FuzzParseServerURL(f *testing.F) {
	for _, s := range []string{
		"https://dhow.example.com",
		"https://dhow.example.com/",
		"HTTPS://DHOW.EXAMPLE.COM:8443",
		"http://localhost:8080",
		"http://127.0.0.1:8080",
		"http://[::1]:8080",
		"http://dhow.example.com",
		"https://user:pass@dhow.example.com",
		"https://dhow.example.com/sub",
		"https://dhow.example.com?x=1",
		"https://dhow.example.com#x",
		"https:dhow.example.com",
		"https://",
		" https://dhow.example.com ",
		"https://مثال.com",
		"https://dhow.example.com\x00",
		"https://dhow.example.com:443",
	} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, raw string, dev bool) {
		u, err := config.ParseServerURL(raw, dev)
		if err != nil {
			if u != nil {
				t.Fatal("ParseServerURL returned a URL together with an error")
			}
			return
		}
		if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			t.Fatalf("an address with more than a host was accepted: %s", u)
		}
		switch u.Scheme {
		case "https":
		case "http":
			if !dev || (u.Hostname() != "localhost" && !netip.MustParseAddr(u.Hostname()).IsLoopback()) {
				t.Fatalf("plain HTTP accepted outside development on this machine: %s dev=%v", u, dev)
			}
		default:
			t.Fatalf("a scheme other than https or development http: %s", u)
		}
		again, err := config.ParseServerURL(u.String(), dev)
		if err != nil || again.String() != u.String() {
			t.Fatalf("the accepted address is not stable: %s then %v", u, err)
		}
		if origin := config.OriginOf(u); origin == "" || origin[len(origin)-1] == '/' {
			t.Fatalf("a bad origin: %q", origin)
		}
	})
}

func FuzzParseSize(f *testing.F) {
	for _, s := range []string{
		"0", "1", "1B", "1K", "1KiB", "2 GiB", "512M", "1T", "9223372036854775807", "9223372036854775808",
		"8589934592GiB", "-1", "-0", "+5", "1.5G", "", " ", "GiB", "0x10", "1e3", "١٢٣", "1_000", "9007199254740993",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		n, err := config.ParseSize(raw)
		if err != nil {
			if n != 0 {
				t.Fatalf("a refused size came with %d", n)
			}
			return
		}
		if n < 0 {
			t.Fatalf("a negative size: %d", n)
		}
		back, err := config.ParseSize(strconv.FormatInt(n, 10))
		if err != nil || back != n {
			t.Fatalf("a size changed in a round trip: %d then %d (%v)", n, back, err)
		}
	})
}

func FuzzLoad(f *testing.F) {
	f.Add("https://dhow.example.com", "", "2", "4", "4GiB", "512", "30m", "5s", "10.0.0.0/8, fd00::/8", "true", "debug", "", false)
	f.Add("http://localhost:8080", "http://localhost:8080", "1", "0.1", "1MiB", "1", "1m", "1s", "", "", "", "", true)
	f.Add("https://dhow.example.com", "https://other.example.com:443", "16", "64", "1T", "99999999999", "24h", "10m", "0.0.0.0/0", "maybe", "trace", "x@sha256:abc", false)
	f.Add("", "", "0", "-1", "-1", "-1", "-1s", "-1s", "10.0.0.0/33", "", "", "", false)
	f.Add("https://dhow.example.com", "", "1e1", "NaN", "Inf", "1.5", "1d", "forever", "::/0,10.0.0.0/8", "YES", "ERROR", "", false)
	f.Fuzz(func(t *testing.T, url, origin, capacity, cpu, memory, pids, timeout, grace, cidrs, unpinned, level, image string, dev bool) {
		dir := filepath.Join(t.TempDir(), "state")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		values := map[string]string{
			config.EnvURL: url, config.EnvServerOrigin: origin, config.EnvStateDir: dir, config.EnvCapacity: capacity,
			config.EnvMaxCPU: cpu, config.EnvMaxMemory: memory, config.EnvMaxPids: pids, config.EnvMaxTimeout: timeout,
			config.EnvCancelGrace: grace, config.EnvEgressAllowPrivate: cidrs, config.EnvAllowUnpinned: unpinned,
			config.EnvLogLevel: level, config.EnvCheckoutImage: image,
		}
		machine := config.Machine{CPUMillis: 8000, MemoryBytes: 16 << 30, PidMax: 4 << 20, DiskFree: func(string) (int64, error) { return 50 << 30, nil }}
		cfg, err := config.Load(func(k string) string { return values[k] }, config.Options{Dev: dev, Machine: machine})
		if err != nil {
			if cfg.URL != nil || cfg.Capacity != 0 {
				t.Fatal("Load returned a configuration together with an error")
			}
			return
		}
		if cfg.Capacity < config.MinCapacity || cfg.Capacity > config.MaxCapacity {
			t.Fatalf("a capacity outside its range: %d", cfg.Capacity)
		}
		if cfg.Limits.CPUMillis > machine.CPUMillis || cfg.Limits.CPUMillis < 100 || cfg.Limits.Pids > machine.PidMax || cfg.Limits.Pids < 1 {
			t.Fatalf("limits outside the machine: %+v", cfg.Limits)
		}
		if cfg.Limits.MemoryBytes <= 0 || cfg.Limits.MemoryBytes > machine.MemoryBytes || cfg.Limits.DiskBytes < 0 {
			t.Fatalf("memory limits outside the machine: %+v", cfg.Limits)
		}
		if cfg.Limits.Timeout < config.MinTimeout || cfg.Limits.Timeout > config.MaxTimeout || cfg.CancelGrace < time.Second {
			t.Fatalf("a time limit outside its range: %+v grace=%s", cfg.Limits, cfg.CancelGrace)
		}
		if cfg.DiskMode != config.DiskModeTmpfs {
			t.Fatalf("an unenforced disk mode was accepted: %q", cfg.DiskMode)
		}
		if cfg.URL != nil && cfg.URL.Scheme != "https" && !dev {
			t.Fatalf("a server address without TLS outside development: %s", cfg.URL)
		}
		for _, p := range cfg.EgressAllowPrivate {
			if p != p.Masked() || p.Bits() == 0 {
				t.Fatalf("an allowed range that is not canonical or covers everything: %s", p)
			}
		}
	})
}
