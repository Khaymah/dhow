package client_test

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	client "github.com/Khaymah/dhow/apps/runner/internal/Client"
	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	"github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1/runnerv1connect"
)

type windowGate struct {
	current int
	mu      sync.Mutex
	seen    []string
}

func (w *windowGate) interceptor() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			sent := req.Header().Get(config.ProtocolHeader)
			w.mu.Lock()
			w.seen = append(w.seen, sent)
			w.mu.Unlock()
			lowest := max(1, w.current-1)
			if p, err := strconv.Atoi(sent); err == nil && p >= lowest && p <= w.current {
				return next(ctx, req)
			}
			e := connect.NewError(connect.CodeFailedPrecondition, errors.New(client.CodeUpgradeRequired))
			e.Meta().Set(config.ProtocolMinHeader, strconv.Itoa(lowest))
			e.Meta().Set(config.ProtocolCurrentHeader, strconv.Itoa(w.current))
			if highest, err := strconv.Atoi(req.Header().Get(config.ProtocolMaxHeader)); err == nil && min(highest, w.current) >= lowest {
				e.Meta().Set(config.ProtocolSelectedHeader, strconv.Itoa(min(highest, w.current)))
			}
			return nil, e
		}
	})
}

func (w *windowGate) sent() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.seen...)
}

func windowFixture(t *testing.T, current int, lowest, highest int) (*client.Client, *windowGate, *fakeAuth) {
	t.Helper()
	id := testIdentity(t)
	f := &fakeAuth{id: id, valid: map[string]bool{}}
	gate := &windowGate{current: current}
	opts := connect.WithInterceptors(gate.interceptor())
	mux := http.NewServeMux()
	mux.Handle(runnerv1connect.NewAuthServiceHandler(f, opts))
	mux.Handle(runnerv1connect.NewLeaseServiceHandler(f, opts))
	root := http.NewServeMux()
	root.Handle(config.APIPrefix+"/", http.StripPrefix(config.APIPrefix, mux))
	srv := httptest.NewUnstartedServer(root)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600))
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	c, err := client.New(client.Options{
		BaseURL: u, CAFile: ca, Version: "test", Identity: id, ProtocolMin: lowest, ProtocolMax: highest,
	})
	require.NoError(t, err)
	return c, gate, f
}

func TestProtocolWindowFromTheRunnerSide(t *testing.T) {
	tests := []struct {
		name      string
		server    int
		min, max  int
		works     bool
		finalSent string
		message   string
	}{
		{"same version", 3, 3, 3, true, "3", ""},
		{"runner one behind the server", 3, 2, 2, true, "2", ""},
		{"runner newer steps down to the server version", 3, 2, 4, true, "3", ""},
		{"runner newer and knows only newer versions", 3, 4, 4, false, "4", "update the server"},
		{"runner two behind the server", 3, 1, 1, false, "1", "update dhow-runner"},
		{"runner newer and the shared version is below its minimum", 3, 4, 5, false, "5", "update the server"},
		{"runner newer with a wide range", 5, 2, 9, true, "5", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, gate, _ := windowFixture(t, tt.server, tt.min, tt.max)
			_, err := c.Heartbeat(context.Background(), ref)
			if tt.works {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				assert.ErrorIs(t, err, client.ErrUpgradeRequired)
				assert.True(t, client.Fatal(err))
				var pe *client.ProtocolError
				require.True(t, errors.As(err, &pe))
				assert.Contains(t, pe.Error(), tt.message)
			}
			seen := gate.sent()
			require.NotEmpty(t, seen)
			assert.Equal(t, strconv.Itoa(tt.max), seen[0])
			assert.Equal(t, tt.finalSent, seen[len(seen)-1])
		})
	}
}

func TestProtocolStepDownIsRememberedAndBounded(t *testing.T) {
	c, gate, f := windowFixture(t, 3, 2, 4)
	_, err := c.Heartbeat(context.Background(), ref)
	require.NoError(t, err)
	before := len(gate.sent())
	_, err = c.Heartbeat(context.Background(), ref)
	require.NoError(t, err)
	seen := gate.sent()
	assert.Equal(t, "3", seen[len(seen)-1])
	assert.Equal(t, 1, len(seen)-before)
	assert.Equal(t, int32(2), f.heartbeats.Load())
}
