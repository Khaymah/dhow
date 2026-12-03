package client_test

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	client "github.com/Khaymah/dhow/apps/runner/internal/Client"
	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	"github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1/runnerv1connect"
)

type recorder struct {
	mu    sync.Mutex
	sent  []string
	hosts []string
}

func (r *recorder) add(protocol, host string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, protocol)
	r.hosts = append(r.hosts, host)
}

func (r *recorder) protocols() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.sent...)
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type scenario struct {
	min, max int
	rpc      connect.Interceptor
	blob     http.HandlerFunc
	log      *slog.Logger
	now      func() time.Time
}

func refusing(rec *recorder, message string, meta map[string]string) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			rec.add(req.Header().Get(config.ProtocolHeader), req.Peer().Addr)
			e := connect.NewError(connect.CodeFailedPrecondition, errors.New(message))
			for k, v := range meta {
				e.Meta().Set(k, v)
			}
			return nil, e
		}
	})
}

func start(t *testing.T, sc scenario) (*client.Client, *fakeAuth, string) {
	t.Helper()
	id := testIdentity(t)
	f := &fakeAuth{id: id, valid: map[string]bool{}}
	opts := connect.WithInterceptors(sc.rpc)
	mux := http.NewServeMux()
	mux.Handle(runnerv1connect.NewAuthServiceHandler(f, opts))
	mux.Handle(runnerv1connect.NewLeaseServiceHandler(f, opts))
	if sc.blob != nil {
		mux.HandleFunc("/blobs/", sc.blob)
	}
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
		BaseURL: u, CAFile: ca, Version: "test", Identity: id, ProtocolMin: sc.min, ProtocolMax: sc.max, Log: sc.log, Now: sc.now,
	})
	require.NoError(t, err)
	return c, f, u.Host
}

func TestForgedSelectedIsNeverFollowedBlindly(t *testing.T) {
	upgrade := client.CodeUpgradeRequired
	tests := []struct {
		name      string
		min, max  int
		message   string
		selected  string
		wantSent  []string
		protocolE bool
	}{
		{"selected equals what was sent", 2, 4, upgrade, "4", []string{"4"}, true},
		{"selected above what was sent", 2, 4, upgrade, "9", []string{"4"}, true},
		{"selected below the runner minimum", 3, 4, upgrade, "2", []string{"4"}, true},
		{"selected not a number", 2, 4, upgrade, "three", []string{"4"}, true},
		{"selected overflows", 2, 4, upgrade, "99999999999999999999", []string{"4"}, true},
		{"selected negative", 2, 4, upgrade, "-3", []string{"4"}, true},
		{"selected zero", 1, 4, upgrade, "0", []string{"4"}, true},
		{"selected inside the range steps down once", 2, 4, upgrade, "3", []string{"4", "3"}, true},
		{"not the upgrade refusal", 2, 4, "LEASE_LOST", "3", []string{"4"}, false},
		{"downgrade to the version before the minimum", 3, 3, upgrade, "2", []string{"3"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &recorder{}
			meta := map[string]string{config.ProtocolSelectedHeader: tt.selected}
			c, _, _ := start(t, scenario{min: tt.min, max: tt.max, rpc: refusing(rec, tt.message, meta)})
			_, err := c.Heartbeat(context.Background(), ref)
			require.Error(t, err)
			assert.Equal(t, tt.wantSent, rec.protocols())
			var pe *client.ProtocolError
			assert.Equal(t, tt.protocolE, errors.As(err, &pe))
			assert.Equal(t, tt.protocolE, errors.Is(err, client.ErrUpgradeRequired))
			if !tt.protocolE {
				assert.False(t, client.Fatal(err))
			}
		})
	}
}

func TestStepDownIsLoggedAndExpires(t *testing.T) {
	var buf bytes.Buffer
	clk := &clock{now: time.Unix(1_700_000_000, 0)}
	gate := &windowGate{current: 3}
	c, f, _ := start(t, scenario{
		min: 2, max: 4, rpc: gate.interceptor(), now: clk.Now,
		log: slog.New(slog.NewJSONHandler(&buf, nil)),
	})
	_, err := c.Heartbeat(context.Background(), ref)
	require.NoError(t, err)
	assert.Contains(t, buf.String(), "stepping down")
	assert.Contains(t, buf.String(), `"sent":4`)
	assert.Contains(t, buf.String(), `"selected":3`)
	assert.NotContains(t, buf.String(), config.AccessTokenPrefix)

	steps := []struct {
		name    string
		advance time.Duration
		firstIs string
	}{
		{"before the retry time it stays down", config.ProtocolRetryAfter / 2, "3"},
		{"after the retry time it tries the highest again", config.ProtocolRetryAfter, "4"},
	}
	for _, step := range steps {
		clk.Advance(step.advance)
		before := len(gate.sent())
		_, err = c.Heartbeat(context.Background(), ref)
		require.NoError(t, err, step.name)
		seen := gate.sent()[before:]
		require.NotEmpty(t, seen, step.name)
		assert.Equal(t, step.firstIs, seen[0], step.name)
		assert.Equal(t, "3", seen[len(seen)-1], step.name)
	}
	assert.GreaterOrEqual(t, f.heartbeats.Load(), int32(3))
}

func blobScript(rec *recorder, steps []func(w http.ResponseWriter)) http.HandlerFunc {
	var mu sync.Mutex
	n := 0
	return func(w http.ResponseWriter, r *http.Request) {
		rec.add(r.Header.Get(config.ProtocolHeader), r.Host)
		mu.Lock()
		i := min(n, len(steps)-1)
		n++
		mu.Unlock()
		steps[i](w)
	}
}

func refuse412(selected string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set(config.ProtocolMinHeader, "3")
		w.Header().Set(config.ProtocolCurrentHeader, "4")
		if selected != "" {
			w.Header().Set(config.ProtocolSelectedHeader, selected)
		}
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = w.Write([]byte(`{"Code":"RUNNER_UPGRADE_REQUIRED"}`))
	}
}

func unauthorized(w http.ResponseWriter) {
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"Code":"UNAUTHENTICATED"}`))
}

func okBlob(w http.ResponseWriter) {
	w.Header().Set("Content-Length", "2")
	_, _ = w.Write([]byte("ok"))
}

func TestBlobPathNegotiates(t *testing.T) {
	tests := []struct {
		name      string
		min, max  int
		steps     []func(w http.ResponseWriter)
		wantSent  []string
		protocolE bool
	}{
		{"refusal without a shared version", 2, 4, []func(http.ResponseWriter){refuse412("")}, []string{"4"}, true},
		{"refusal below the runner minimum", 4, 4, []func(http.ResponseWriter){refuse412("3")}, []string{"4"}, true},
		{"steps down and retries once", 2, 4, []func(http.ResponseWriter){refuse412("3"), okBlob}, []string{"4", "3"}, false},
		{"keeps refusing after the step down", 2, 4, []func(http.ResponseWriter){refuse412("3")}, []string{"4", "3"}, true},
		{"unauthorized then refused is bounded", 2, 4, []func(http.ResponseWriter){unauthorized, refuse412("3")}, []string{"4", "4", "3"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &recorder{}
			gate := &windowGate{current: 4}
			c, _, host := start(t, scenario{min: tt.min, max: tt.max, rpc: gate.interceptor(), blob: blobScript(rec, tt.steps)})
			b, err := c.GetBlob(context.Background(), ref, "sha256-"+strconv.Itoa(len(tt.name)), "dl")
			if tt.protocolE {
				require.Error(t, err)
				var pe *client.ProtocolError
				assert.True(t, errors.As(err, &pe))
				assert.ErrorIs(t, err, client.ErrUpgradeRequired)
			} else {
				require.NoError(t, err)
				_ = b.Body.Close()
			}
			assert.Equal(t, tt.wantSent, rec.protocols())
			for _, h := range rec.hosts {
				assert.Equal(t, host, h)
			}
		})
	}
}
