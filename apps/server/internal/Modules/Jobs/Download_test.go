package jobs

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

const downloadSize = 8 * config.LogDownloadChunkBytes

type tripReader struct {
	inner  io.Reader
	after  int
	reads  int
	onTrip func()
}

func (r *tripReader) Read(p []byte) (int, error) {
	r.reads++
	if r.reads == r.after && r.onTrip != nil {
		r.onTrip()
	}
	return r.inner.Read(p)
}

type protocol struct {
	name  string
	proto string
	h2    bool
}

var protocols = []protocol{{name: "HTTP/1.1", proto: "HTTP/1.1"}, {name: "direct HTTP/2", proto: "HTTP/2.0", h2: true}}

func serve(t *testing.T, p protocol, h http.HandlerFunc) *http.Client {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.EnableHTTP2 = p.h2
	if p.h2 {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	client := srv.Client()
	if p.h2 {
		client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h2"}}
		client.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	}
	client.Transport = withBase(client.Transport, srv.URL)
	return client
}

type baseTransport struct {
	inner http.RoundTripper
	base  string
}

func withBase(inner http.RoundTripper, base string) http.RoundTripper {
	return baseTransport{inner: inner, base: base}
}

func (b baseTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	u := *r.URL
	target, err := http.NewRequestWithContext(r.Context(), r.Method, b.base+u.Path, http.NoBody)
	if err != nil {
		return nil, err
	}
	return b.inner.RoundTrip(target)
}

func newTestService() *Service {
	return NewService(Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func TestADownloadIsWholeAndSaysItsLengthOnEveryProtocol(t *testing.T) {
	for _, p := range protocols {
		t.Run(p.name, func(t *testing.T) {
			s := newTestService()
			org := uuid.New()
			want := bytes.Repeat([]byte("a line of the log\n"), downloadSize/18)
			client := serve(t, p, func(w http.ResponseWriter, r *http.Request) {
				d := s.newDownload(r.Context(), org, "job.log", bytes.NewReader(want), int64(len(want)))
				_ = d.Serve(w, func(context.Context) error { return nil })
			})
			res, err := client.Get("http://x/file")
			require.NoError(t, err)
			defer func() { _ = res.Body.Close() }()
			assert.Equal(t, p.proto, res.Proto)
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			assert.Equal(t, want, body)
			assert.Equal(t, strconv.Itoa(len(want)), res.Header.Get("Content-Length"))
			assert.Equal(t, "nosniff", res.Header.Get("X-Content-Type-Options"))
			assert.Equal(t, "no-store", res.Header.Get("Cache-Control"))
		})
	}
}

func TestADownloadCutByAnAccessChangeEndsShortOfItsLengthOnEveryProtocol(t *testing.T) {
	for _, p := range protocols {
		t.Run(p.name, func(t *testing.T) {
			s := newTestService()
			org := uuid.New()
			errRevoked := errors.New("the member lost access")
			var revoked bool
			body := &tripReader{inner: bytes.NewReader(make([]byte, downloadSize)), after: 3, onTrip: func() {
				revoked = true
				s.revoke.Bump(org)
			}}
			client := serve(t, p, func(w http.ResponseWriter, r *http.Request) {
				d := s.newDownload(r.Context(), org, "job.log", body, downloadSize)
				_ = d.Serve(w, func(context.Context) error {
					if revoked {
						return errRevoked
					}
					return nil
				})
			})
			res, err := client.Get("http://x/file")
			require.NoError(t, err)
			defer func() { _ = res.Body.Close() }()
			assert.Equal(t, p.proto, res.Proto)
			assert.Equal(t, strconv.Itoa(downloadSize), res.Header.Get("Content-Length"))
			got, err := io.ReadAll(res.Body)
			require.Error(t, err, "a cut download must fail on the client, never look whole")
			assert.Less(t, len(got), downloadSize)
			assert.Less(t, body.reads, 8, "the server stopped reading as soon as access was lost")
		})
	}
}

func TestADownloadOfAnotherOrganizationIsNotCutByThisOnesAccessChange(t *testing.T) {
	s := newTestService()
	org := uuid.New()
	body := &tripReader{inner: bytes.NewReader(make([]byte, downloadSize)), after: 3, onTrip: func() { s.revoke.Bump(uuid.New()) }}
	rec := httptest.NewRecorder()
	d := s.newDownload(context.Background(), org, "job.log", body, downloadSize)
	require.NoError(t, d.Serve(rec, func(context.Context) error { return errors.New("must not be asked") }))
	assert.Equal(t, downloadSize, rec.Body.Len())
}
