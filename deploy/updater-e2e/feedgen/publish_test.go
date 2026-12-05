package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

func post(t *testing.T, url string) int {
	t.Helper()
	res, err := http.Post(url, "text/plain", nil)
	require.NoError(t, err)
	require.NoError(t, res.Body.Close())
	return res.StatusCode
}

func TestThePublishEndpointAddsAReleaseAndTheCounterSkipsItsOwnCalls(t *testing.T) {
	dir := t.TempDir()
	bins, out, state := filepath.Join(dir, "bins"), filepath.Join(dir, "feed"), filepath.Join(dir, "state")
	require.NoError(t, os.MkdirAll(bins, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bins, "dhow-server-1.0.1"), []byte("\x7fELF one"), 0o755))
	require.NoError(t, initState([]string{"-state", state, "-root-out", filepath.Join(dir, "root.json"), "-tls-out", filepath.Join(dir, "tls")}))
	f, err := loadFeed(state, out, time.Now().UTC())
	require.NoError(t, err)
	p := &publisher{feed: f, bins: bins}
	srv := httptest.NewServer(p.handler(http.FileServer(http.Dir(out))))
	t.Cleanup(srv.Close)

	assert.Equal(t, http.StatusOK, post(t, srv.URL+publishPath+"?version=1.0.1"))
	for _, bad := range []string{"../../etc/passwd", "1.0", "9.9.9"} {
		assert.Equal(t, http.StatusBadRequest, post(t, srv.URL+publishPath+"?version="+bad), bad)
	}
	assert.FileExists(t, filepath.Join(out, "v1.0.1", updatefeed.ReleaseTargetName))
	res, err := http.Get(srv.URL + "/1.root.json")
	require.NoError(t, err)
	require.NoError(t, res.Body.Close())
	assert.EqualValues(t, 1, p.count.Load())
}
