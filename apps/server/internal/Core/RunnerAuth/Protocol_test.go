package runnerauth_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
	runnerauth "github.com/Khaymah/dhow/apps/server/internal/Core/RunnerAuth"
)

func protocolGate(t *testing.T, server int, procedure string, rule policy.Rule, header http.Header) error {
	t.Helper()
	table := policy.NewTable(rule)
	g := runnerauth.NewGate(runnerauth.GateOptions{Verifier: &fakeVerifier{}, Log: slog.New(slog.DiscardHandler), Protocol: server})
	_, err := runnerauth.CheckForTest(context.Background(), g, table, procedure, header)
	return err
}

func TestProtocolWindow(t *testing.T) {
	tests := []struct {
		name     string
		server   int
		protocol string
		max      string
		accepted bool
		min      string
		selected string
	}{
		{"same version", 3, "3", "", true, "", ""},
		{"previous version", 3, "2", "", true, "", ""},
		{"two behind", 3, "1", "", false, "2", ""},
		{"two behind announcing its max", 3, "1", "1", false, "2", ""},
		{"one ahead", 3, "4", "", false, "2", ""},
		{"one ahead steps down to the server version", 3, "4", "4", false, "2", "3"},
		{"far ahead steps down to the server version", 3, "9", "9", false, "2", "3"},
		{"ahead and the shared version is outside the window", 5, "9", "3", false, "4", ""},
		{"ahead with a max inside the window", 5, "9", "4", false, "4", "4"},
		{"no protocol header", 3, "", "", false, "2", ""},
		{"zero", 3, "0", "", false, "2", ""},
		{"negative", 3, "-1", "", false, "2", ""},
		{"plus sign", 3, "+3", "", false, "2", ""},
		{"leading zero", 3, "03", "", false, "2", ""},
		{"text", 3, "three", "", false, "2", ""},
		{"overflow", 3, "99999999999999999999", "", false, "2", ""},
		{"bad max is ignored", 3, "4", "x", false, "2", ""},
		{"first protocol has no previous", 1, "0", "", false, "1", ""},
		{"first protocol accepts itself", 1, "1", "", true, "", ""},
		{"first protocol refuses the next", 1, "2", "2", false, "1", "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := http.Header{}
			if tt.protocol != "" {
				h.Set(config.RunnerProtocolHeader, tt.protocol)
			}
			if tt.max != "" {
				h.Set(config.RunnerProtocolMaxHeader, tt.max)
			}
			err := protocolGate(t, tt.server, "/svc/Register", policy.Runner("/svc/Register", policy.RunnerRegistration), h)
			if tt.accepted {
				require.NoError(t, err)
				return
			}
			var ce *connect.Error
			require.True(t, errors.As(err, &ce), "%v", err)
			assert.Equal(t, connect.CodeFailedPrecondition, ce.Code())
			assert.Equal(t, "RUNNER_UPGRADE_REQUIRED", ce.Message())
			assert.Equal(t, tt.min, ce.Meta().Get(config.RunnerProtocolMinHeader))
			assert.Equal(t, strconv.Itoa(tt.server), ce.Meta().Get(config.RunnerProtocolCurrentHeader))
			assert.Equal(t, tt.selected, ce.Meta().Get(config.RunnerProtocolSelectedHeader))
		})
	}
}

func TestProtocolWindowKeepsAuthentication(t *testing.T) {
	h := http.Header{}
	h.Set(config.RunnerProtocolHeader, "2")
	err := protocolGate(t, 3, "/svc/Session", policy.Runner("/svc/Session", policy.RunnerSession), h)
	assert.Equal(t, "UNAUTHENTICATED", connectMessage(t, err))
}

func TestProtocolDefaultsToCurrent(t *testing.T) {
	assert.Equal(t, config.RunnerProtocolVersion, strconv.Itoa(config.RunnerProtocolCurrent))
	h := http.Header{}
	h.Set(config.RunnerProtocolHeader, config.RunnerProtocolVersion)
	require.NoError(t, protocolGate(t, 0, "/svc/Register", policy.Runner("/svc/Register", policy.RunnerRegistration), h))
}

func TestProtocolRefusalOverHTTPCarriesWindow(t *testing.T) {
	table := policy.NewTable(policy.Runner("/blobs", policy.RunnerSession))
	g := runnerauth.NewGate(runnerauth.GateOptions{Verifier: &fakeVerifier{}, Log: slog.New(slog.DiscardHandler), Protocol: 3})
	called := false
	h := g.HTTP(table, http.MethodPost, "/blobs")(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	req := httptest.NewRequest(http.MethodPost, "/blobs", nil)
	req.Header.Set(config.RunnerProtocolHeader, "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.False(t, called)
	assert.Equal(t, http.StatusPreconditionFailed, rec.Code)
	assert.Contains(t, rec.Body.String(), "RUNNER_UPGRADE_REQUIRED")
	assert.Equal(t, "2", rec.Header().Get(config.RunnerProtocolMinHeader))
	assert.Equal(t, "3", rec.Header().Get(config.RunnerProtocolCurrentHeader))
}

func TestProtocolHeaderShapes(t *testing.T) {
	tests := []struct {
		name     string
		values   []string
		key      string
		accepted bool
	}{
		{"single valid value", []string{"3"}, "Dhow-Protocol", true},
		{"duplicate headers with the same value", []string{"3", "3"}, "Dhow-Protocol", false},
		{"duplicate headers valid first", []string{"3", "1"}, "Dhow-Protocol", false},
		{"duplicate headers valid last", []string{"1", "3"}, "Dhow-Protocol", false},
		{"comma separated list", []string{"3, 2"}, "Dhow-Protocol", false},
		{"very long value", []string{strings.Repeat("9", 8192)}, "Dhow-Protocol", false},
		{"very long valid prefix", []string{"3" + strings.Repeat(" ", 8192)}, "Dhow-Protocol", false},
		{"inner whitespace", []string{"3 3"}, "Dhow-Protocol", false},
		{"trailing whitespace", []string{"3 "}, "Dhow-Protocol", false},
		{"tab", []string{"3\t"}, "Dhow-Protocol", false},
		{"non canonical header name", []string{"3"}, "dhow-protocol", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := http.Header{}
			h[tt.key] = tt.values
			err := protocolGate(t, 3, "/svc/Register", policy.Runner("/svc/Register", policy.RunnerRegistration), h)
			if tt.accepted {
				require.NoError(t, err)
				return
			}
			assert.Equal(t, "RUNNER_UPGRADE_REQUIRED", connectMessage(t, err))
		})
	}
}

func TestProtocolLowercaseHeaderOnTheWire(t *testing.T) {
	table := policy.NewTable(policy.Runner("/blobs", policy.RunnerRegistration))
	g := runnerauth.NewGate(runnerauth.GateOptions{Verifier: &fakeVerifier{}, Log: slog.New(slog.DiscardHandler), Protocol: 3})
	srv := httptest.NewServer(g.HTTP(table, http.MethodPost, "/blobs")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
	t.Cleanup(srv.Close)
	for name, want := range map[string]int{"dhow-protocol": http.StatusNoContent, "DHOW-PROTOCOL": http.StatusNoContent} {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		require.NoError(t, err)
		_, err = conn.Write([]byte("POST /blobs HTTP/1.1\r\nHost: x\r\n" + name + ": 3\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
		require.NoError(t, err)
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		require.NoError(t, err)
		assert.Equal(t, want, res.StatusCode, name)
		_ = res.Body.Close()
		_ = conn.Close()
	}
}

func TestProtocolIsCheckedBeforeCredentials(t *testing.T) {
	session := policy.Runner("/svc/Session", policy.RunnerSession)
	tests := []struct {
		name   string
		header http.Header
		want   string
	}{
		{"bad protocol, no token, no cookie", header(config.RunnerProtocolHeader, "9"), "RUNNER_UPGRADE_REQUIRED"},
		{"missing protocol, no token, no cookie", header(config.RunnerProtocolHeader, ""), "RUNNER_UPGRADE_REQUIRED"},
		{"bad protocol with a browser cookie", header(config.RunnerProtocolHeader, "9", "Cookie", config.SessionCookieName+"=x"), "RUNNER_UPGRADE_REQUIRED"},
		{"good protocol, no token", header(config.RunnerProtocolHeader, "3"), "UNAUTHENTICATED"},
		{"previous protocol, no token", header(config.RunnerProtocolHeader, "2"), "UNAUTHENTICATED"},
		{"previous protocol with a browser cookie", header(config.RunnerProtocolHeader, "2", "Cookie", config.SessionCookieName+"=x"), "UNAUTHENTICATED"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, connectMessage(t, protocolGate(t, 3, "/svc/Session", session, tt.header)))
		})
	}
}

func TestProtocolOptionFallsBackToCurrent(t *testing.T) {
	for _, option := range []int{-1, 0} {
		t.Run(strconv.Itoa(option), func(t *testing.T) {
			ok := header(config.RunnerProtocolHeader, config.RunnerProtocolVersion)
			require.NoError(t, protocolGate(t, option, "/svc/Register", policy.Runner("/svc/Register", policy.RunnerRegistration), ok))
			bad := header(config.RunnerProtocolHeader, "2")
			assert.Equal(t, "RUNNER_UPGRADE_REQUIRED", connectMessage(t, protocolGate(t, option, "/svc/Register", policy.Runner("/svc/Register", policy.RunnerRegistration), bad)))
		})
	}
}

func TestOlderProtocolIsLoggedWithoutSecrets(t *testing.T) {
	tests := []struct {
		name   string
		sent   string
		logged bool
	}{
		{"current is silent", "3", false},
		{"previous is logged", "2", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			table := policy.NewTable(policy.Runner("/svc/Register", policy.RunnerRegistration))
			g := runnerauth.NewGate(runnerauth.GateOptions{Verifier: &fakeVerifier{}, Log: slog.New(slog.NewJSONHandler(&buf, nil)), Protocol: 3})
			h := header(config.RunnerProtocolHeader, tt.sent, "Authorization", "Bearer dhow_rat_secretvalue")
			_, err := runnerauth.CheckForTest(context.Background(), g, table, "/svc/Register", h)
			require.NoError(t, err)
			assert.Equal(t, tt.logged, buf.Len() > 0)
			assert.NotContains(t, buf.String(), "secretvalue")
			if tt.logged {
				assert.Contains(t, buf.String(), `"protocol":2`)
				assert.Contains(t, buf.String(), `"current":3`)
			}
		})
	}
}
