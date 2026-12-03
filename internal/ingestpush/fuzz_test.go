package ingestpush_test

import (
	"encoding/hex"
	"encoding/json"
	"maps"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/Khaymah/dhow/internal/ingestpush"
)

func FuzzEndpoint(f *testing.F) {
	for _, s := range []string{
		"https://dhow.example.com",
		"https://dhow.example.com/base/",
		"http://127.0.0.1:8080",
		"http://[::1]:8080",
		"http://localhost",
		"http://dhow.example.com",
		"https://user:pass@dhow.example.com",
		"https://dhow.example.com?x=1",
		"https://dhow.example.com#frag",
		"https://dhow.example.com/%2e%2e/x",
		"https://dhow.example.com:99999",
		"https://",
		"//dhow.example.com",
		"https:dhow.example.com",
		"https://dhow.example.com\\@evil.example",
		"HTTPS://DHOW.EXAMPLE.COM",
		"https://مثال.com",
		"https://dhow.example.com/\x00",
	} {
		f.Add(s, []byte{0xab, 0xcd})
	}
	f.Fuzz(func(t *testing.T, server string, raw []byte) {
		if len(raw) == 0 {
			return
		}
		digest := hex.EncodeToString(raw)
		u, err := ingestpush.Endpoint(server, digest)
		if err != nil {
			if u != nil {
				t.Fatal("Endpoint returned a URL together with an error")
			}
			return
		}
		if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
			t.Fatalf("an endpoint carries credentials, a query, a fragment or no host: %s", u)
		}
		if strings.ContainsAny(server, "#?") {
			t.Fatalf("a server with a query or fragment mark was accepted: %q", server)
		}
		switch u.Scheme {
		case "https":
		case "http":
			if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
				t.Fatalf("plain HTTP to a host that is not this machine: %s", u)
			}
		default:
			t.Fatalf("a scheme other than https or loopback http: %s", u)
		}
		if !strings.HasSuffix(u.Path, "ingest/v1/artifacts/"+digest) {
			t.Fatalf("the digest is not the last path element: %s", u)
		}
		back, err := url.Parse(u.String())
		if err != nil || back.Host != u.Host {
			t.Fatalf("the endpoint changes host when it is written and read again: %s", u)
		}
		base, _ := url.Parse(server)
		if base.Host != u.Host {
			t.Fatalf("the endpoint host %q differs from the server host %q", u.Host, base.Host)
		}
	})
}

func FuzzProvenanceJSON(f *testing.F) {
	for _, s := range []string{
		`{}`,
		`{"Repo":"dhow","Run":"42"}`,
		`{"A":"` + strings.Repeat("x", 256) + `"}`,
		`{"A":"` + strings.Repeat("x", 257) + `"}`,
		`{"1bad":"v"}`,
		`{"Key":"line\nbreak"}`,
		"{\"Key\":\"zero\u200bwidth\"}",
		`{"Key":"مرحبا"}`,
		`{"K":"\ud800"}`,
		`{"Key":"\u0000"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var in map[string]string
		if json.Unmarshal(raw, &in) != nil {
			return
		}
		out, err := ingestpush.ProvenanceJSON(in)
		if err != nil {
			if out != "" {
				t.Fatal("ProvenanceJSON returned text together with an error")
			}
			return
		}
		if len(out) > ingestpush.ProvenanceBytes {
			t.Fatalf("%d bytes past the limit", len(out))
		}
		if len(in) == 0 {
			if out != "" {
				t.Fatalf("empty provenance produced %q", out)
			}
			return
		}
		if len(in) > ingestpush.ProvenanceFields {
			t.Fatalf("%d fields were accepted", len(in))
		}
		var back map[string]string
		if err := json.Unmarshal([]byte(out), &back); err != nil || !maps.Equal(back, in) {
			t.Fatalf("provenance changed in a round trip: %v then %q", in, out)
		}
		for k, v := range in {
			if len(v) > ingestpush.ProvenanceValue || strings.ContainsAny(k+v, "\x00\n\r") {
				t.Fatalf("an unsafe field was accepted: %q=%q", k, v)
			}
		}
	})
}

func FuzzValidToken(f *testing.F) {
	for _, s := range []string{
		ingestpush.TokenPrefix + strings.Repeat("a", 43),
		ingestpush.TokenPrefix + strings.Repeat("a", 42),
		ingestpush.TokenPrefix + strings.Repeat("a", 44),
		ingestpush.TokenPrefix + strings.Repeat("-", 43) + "\n",
		"\n" + ingestpush.TokenPrefix + strings.Repeat("a", 43),
		ingestpush.TokenPrefix + strings.Repeat("ا", 43),
		"",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, token string) {
		if !ingestpush.ValidToken(token) {
			return
		}
		if len(token) != len(ingestpush.TokenPrefix)+43 || !strings.HasPrefix(token, ingestpush.TokenPrefix) {
			t.Fatalf("a token of the wrong shape was accepted: %q", token)
		}
		if strings.ContainsAny(token, "\r\n\x00 ") {
			t.Fatalf("a token with a header-breaking byte was accepted: %q", token)
		}
	})
}
