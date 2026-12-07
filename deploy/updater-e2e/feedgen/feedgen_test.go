package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

func TestTheGeneratedFeedVerifiesAgainstItsOwnRootAndListsEveryRelease(t *testing.T) {
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good"), filepath.Join(dir, "bad")
	require.NoError(t, os.WriteFile(good, []byte("\x7fELF good"), 0o755))
	require.NoError(t, os.WriteFile(bad, []byte("\x7fELF bad"), 0o755))
	out, rootOut, tlsOut := filepath.Join(dir, "feed"), filepath.Join(dir, "root", "1.root.json"), filepath.Join(dir, "tls")
	state := filepath.Join(dir, "state")
	require.NoError(t, initState([]string{"-state", state, "-root-out", rootOut, "-tls-out", tlsOut, "-host", "10.0.2.2"}))
	require.NoError(t, publish([]string{"-state", state, "-out", out, "1.0.1=" + good, "1.0.2=" + bad}))

	root, err := os.ReadFile(rootOut)
	require.NoError(t, err)
	marked, err := updatefeed.IsTestRoot(root)
	require.NoError(t, err)
	assert.True(t, marked, "the generated root is marked as a test root")

	srv := httptest.NewServer(http.FileServer(http.Dir(out)))
	t.Cleanup(srv.Close)
	network := updatefeed.NetworkOptions{
		Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, AllowHTTP: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
	meta, err := updatefeed.NewHTTPSource(srv.URL+"/", updatefeed.MetadataClient(network), true)
	require.NoError(t, err)
	targets, err := updatefeed.NewHTTPSource(srv.URL+"/", updatefeed.MetadataClient(network), true)
	require.NoError(t, err)
	client, err := updatefeed.New(updatefeed.Options{Root: root, Metadata: meta, Targets: targets})
	require.NoError(t, err)
	result, err := client.Refresh(t.Context(), updatefeed.State{})
	require.NoError(t, err)
	assert.Contains(t, result.Targets, "v1.0.1/"+updatefeed.ReleaseTargetName)
	assert.Contains(t, result.Targets, "v1.0.2/"+updatefeed.ReleaseTargetName)
	for _, name := range []string{"ca.pem", "server.pem", "server.key"} {
		assert.FileExists(t, filepath.Join(tlsOut, name))
	}
}
