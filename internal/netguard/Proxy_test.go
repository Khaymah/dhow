package netguard

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func tunnelingProxy(t *testing.T, target string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "connect only", http.StatusMethodNotAllowed)
			return
		}
		upstream, err := net.Dial("tcp", target)
		if err != nil {
			http.Error(w, "no upstream", http.StatusBadGateway)
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		client, _, err := hijacker.Hijack()
		if err != nil {
			_ = upstream.Close()
			return
		}
		go func() { _, _ = io.Copy(upstream, client); _ = upstream.Close() }()
		go func() { _, _ = io.Copy(client, upstream); _ = client.Close() }()
	}))
	t.Cleanup(srv.Close)
	return srv
}

type dialLog struct {
	mu    sync.Mutex
	calls []string
}

func (l *dialLog) record(address string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, address)
}

func (l *dialLog) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

func TestProxyConnectionGoesThroughTheAddressChecks(t *testing.T) {
	target, base, tlsConfig := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	proxy := tunnelingProxy(t, target.Listener.Addr().String())
	proxyURL := &url.URL{Scheme: "http", Host: "proxy.test:3128"}
	log := &dialLog{}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		log.record(address)
		return (&net.Dialer{}).DialContext(ctx, network, proxy.Listener.Addr().String())
	}
	get := func(d Dialer) error {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/", http.NoBody)
		require.NoError(t, err)
		res, err := d.HTTPClient(ClientOptions{TLS: tlsConfig, Proxy: proxyURL}).Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		body, err := ReadLimited(res.Body, 0)
		assert.Equal(t, "ok", string(body))
		return err
	}
	private := Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	at := func(addr string) Lookup { return fixedLookup(map[string][]netip.Addr{"proxy.test": addrs(addr)}) }

	require.NoError(t, get(Dialer{Policy: private, Lookup: at("10.0.0.5"), Dial: dial}))
	assert.Equal(t, []string{"10.0.0.5:3128"}, log.seen(), "only the proxy is dialed, and only after the check")

	before := len(log.seen())
	err := get(Dialer{Policy: private, Lookup: at("169.254.169.254"), Dial: dial})
	require.ErrorIs(t, err, ErrBlocked, "a proxy that resolves to the metadata address is refused")
	err = get(Dialer{Lookup: at("10.0.0.5"), Dial: dial})
	require.ErrorIs(t, err, ErrBlocked, "a private proxy needs an allowed range")
	assert.Len(t, log.seen(), before, "a refused proxy is never dialed")
}

func TestWithoutAProxyTheEnvironmentIsIgnored(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	_, base, tlsConfig := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	d := Dialer{Lookup: fixedLookup(map[string][]netip.Addr{"example.com": addrs("127.0.0.1")}), Policy: Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/", http.NoBody)
	require.NoError(t, err)
	res, err := d.HTTPClient(ClientOptions{TLS: tlsConfig}).Do(req)
	require.NoError(t, err)
	require.NoError(t, res.Body.Close())
}
