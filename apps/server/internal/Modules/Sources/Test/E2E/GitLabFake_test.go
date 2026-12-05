package e2e_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	gitlabHost   = "gitlab.example.test"
	gitlabClient = "dhow-test-application"
	gitlabRemote = "group/app"
	gitlabID     = 77
	redirectURI  = "https://dhow.example.com/connect/gitlab/callback"
)

type recorded struct {
	Method, Path, Auth, Body string
}

type fakeGitLab struct {
	t         *testing.T
	srv       *httptest.Server
	mu        sync.Mutex
	tls       *tls.Config
	port      string
	sshPort   string
	secret    string
	scopes    []string
	level     int
	userTok   string
	projTok   string
	revoked   bool
	code      string
	codeUsed  bool
	challenge string
	calls     []recorded
	fail      map[string]failure
	heads     map[string]string
	nextID    int
	noUID     bool
	sshHost   string
	rotations int
	dead      bool
	spent     map[string]bool
	onHook    func()
	onHead    func()
	onRotate  func()
	selfGone  bool
	httpsURL  bool
}

type failure struct {
	Status     int
	RetryAfter string
	Body       string
	Drop       bool
}

func randomValue(prefix string) string {
	raw := make([]byte, 18)
	_, _ = rand.Read(raw)
	return prefix + hex.EncodeToString(raw)
}

func certificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: gitlabHost}, DNSNames: []string{gitlabHost},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func startGitLab(t *testing.T, ssh sshServer) *fakeGitLab {
	t.Helper()
	cert, pool := certificate(t)
	f := &fakeGitLab{
		t: t, sshPort: ssh.port, secret: randomValue("app-secret-"), scopes: []string{"api"}, level: 40, userTok: randomValue("user-token-"),
		projTok: randomValue("project-token-"), fail: map[string]failure{}, heads: map[string]string{"branches/main": sha}, nextID: 100, spent: map[string]bool{}, sshHost: gitlabHost,
		tls: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
	}
	f.srv = httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	f.srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	_, f.port, _ = net.SplitHostPort(f.srv.Listener.Addr().String())
	return f
}

func (f *fakeGitLab) base() string { return "https://" + gitlabHost + ":" + f.port }

func (f *fakeGitLab) setHead(kind, name, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if value == "" {
		delete(f.heads, kind+"/"+name)
		return
	}
	f.heads[kind+"/"+name] = value
}

func (f *fakeGitLab) failWith(key string, v failure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[key] = v
}

func (f *fakeGitLab) clearFailures() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = map[string]failure{}
}

func (f *fakeGitLab) issueCode(challenge string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.code, f.challenge, f.codeUsed, f.revoked = randomValue("code-"), challenge, false, false
	return f.code
}

func (f *fakeGitLab) called(method, suffix string) []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recorded
	for _, c := range f.calls {
		if c.Method == method && strings.HasSuffix(c.Path, suffix) {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeGitLab) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body != nil {
		_ = json.NewEncoder(w).Encode(body)
	}
}

func (f *fakeGitLab) bearer(r *http.Request, want string) bool {
	return r.Header.Get("Authorization") == "Bearer "+want && (want != f.userTok || !f.revoked) && (want != f.projTok || !f.dead)
}

func (f *fakeGitLab) injected(w http.ResponseWriter, method, path string) bool {
	for key, v := range f.fail {
		m, suffix, _ := strings.Cut(key, " ")
		if m != method || !strings.HasSuffix(path, suffix) {
			continue
		}
		if v.Drop {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return true
		}
		if v.RetryAfter != "" {
			w.Header().Set("Retry-After", v.RetryAfter)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(v.Status)
		_, _ = w.Write([]byte(v.Body))
		return true
	}
	return false
}

func (f *fakeGitLab) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	path := r.URL.EscapedPath()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, recorded{Method: r.Method, Path: path, Auth: r.Header.Get("Authorization"), Body: string(raw)})
	if f.injected(w, r.Method, path) {
		return
	}
	switch {
	case strings.HasPrefix(path, "/oauth/"):
		f.oauth(w, r, path, raw)
	case r.Method == http.MethodGet && path == "/api/v4/personal_access_tokens/self":
		if !f.bearer(r, f.projTok) {
			reply(w, http.StatusUnauthorized, nil)
			return
		}
		reply(w, http.StatusOK, map[string]any{"id": 5, "revoked": f.selfGone, "active": !f.selfGone})
	case r.Method == http.MethodDelete && path == "/api/v4/personal_access_tokens/self":
		if !f.bearer(r, f.projTok) {
			reply(w, http.StatusUnauthorized, nil)
			return
		}
		reply(w, http.StatusNoContent, nil)
	case strings.HasPrefix(path, "/api/v4/projects/"):
		f.projects(w, r, strings.TrimPrefix(path, "/api/v4/projects/"))
	default:
		reply(w, http.StatusNotFound, nil)
	}
}

func (f *fakeGitLab) oauth(w http.ResponseWriter, r *http.Request, path string, raw []byte) {
	form, _ := url.ParseQuery(string(raw))
	switch {
	case r.Method == http.MethodPost && path == "/oauth/token":
		sum := sha256.Sum256([]byte(form.Get("code_verifier")))
		ok := form.Get("client_id") == gitlabClient && form.Get("client_secret") == f.secret && form.Get("grant_type") == "authorization_code" &&
			form.Get("redirect_uri") == redirectURI && form.Get("code") == f.code && !f.codeUsed &&
			base64.RawURLEncoding.EncodeToString(sum[:]) == f.challenge
		if !ok {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		f.codeUsed = true
		reply(w, http.StatusOK, map[string]string{"access_token": f.userTok, "token_type": "Bearer"})
	case r.Method == http.MethodGet && path == "/oauth/token/info":
		if !f.bearer(r, f.userTok) {
			reply(w, http.StatusUnauthorized, nil)
			return
		}
		uid := gitlabClient
		if f.noUID {
			uid = ""
		}
		reply(w, http.StatusOK, map[string]any{"scope": f.scopes, "application": map[string]string{"uid": uid}})
	case r.Method == http.MethodPost && path == "/oauth/revoke":
		if form.Get("token") == f.userTok && form.Get("client_secret") == f.secret {
			f.revoked = true
		}
		reply(w, http.StatusOK, map[string]string{})
	default:
		reply(w, http.StatusNotFound, nil)
	}
}

func (f *fakeGitLab) unlocked(hook func()) {
	f.mu.Unlock()
	defer f.mu.Lock()
	if hook != nil {
		hook()
	}
}

func (f *fakeGitLab) projectView() map[string]any {
	sshURL := "ssh://git@" + f.sshHost + ":" + f.sshPort + "/" + gitlabRemote + ".git"
	if f.httpsURL {
		sshURL = "https://" + gitlabHost + "/" + gitlabRemote + ".git"
	}
	return map[string]any{
		"id": gitlabID, "path_with_namespace": gitlabRemote, "default_branch": "main",
		"ssh_url_to_repo": sshURL,
		"permissions":     map[string]any{"project_access": map[string]int{"access_level": f.level}},
	}
}

func (f *fakeGitLab) projects(w http.ResponseWriter, r *http.Request, rest string) {
	ref, tail, _ := strings.Cut(rest, "/")
	if ref != "group%2Fapp" && ref != strconv.Itoa(gitlabID) {
		reply(w, http.StatusNotFound, map[string]string{"message": "404 Project Not Found"})
		return
	}
	switch {
	case tail == "" && r.Method == http.MethodGet:
		if !f.bearer(r, f.userTok) {
			reply(w, http.StatusUnauthorized, nil)
			return
		}
		reply(w, http.StatusOK, f.projectView())
	case strings.HasPrefix(tail, "deploy_keys") || strings.HasPrefix(tail, "hooks") || tail == "access_tokens":
		f.userWrites(w, r, tail)
	case tail == "access_tokens/self/rotate" && r.Method == http.MethodPost:
		f.unlocked(f.onRotate)
		presented := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if f.spent[presented] {
			f.dead = true
		}
		if !f.bearer(r, f.projTok) {
			reply(w, http.StatusUnauthorized, nil)
			return
		}
		f.rotations++
		f.spent[f.projTok] = true
		f.projTok = randomValue("project-token-")
		reply(w, http.StatusOK, map[string]any{"id": 5, "token": f.projTok, "expires_at": "2027-12-01"})
	case strings.HasPrefix(tail, "repository/"):
		f.unlocked(f.onHead)
		if !f.bearer(r, f.projTok) {
			reply(w, http.StatusUnauthorized, nil)
			return
		}
		name, _ := url.PathUnescape(strings.TrimPrefix(tail, "repository/"))
		if head, ok := f.heads[name]; ok {
			reply(w, http.StatusOK, map[string]any{"name": name, "commit": map[string]string{"id": head}})
			return
		}
		reply(w, http.StatusNotFound, map[string]string{"message": "404 Branch Not Found"})
	case strings.HasPrefix(tail, "statuses/") && r.Method == http.MethodPost:
		if !f.bearer(r, f.projTok) {
			reply(w, http.StatusUnauthorized, nil)
			return
		}
		reply(w, http.StatusCreated, map[string]string{"status": "ok"})
	default:
		reply(w, http.StatusNotFound, nil)
	}
}

func (f *fakeGitLab) userWrites(w http.ResponseWriter, r *http.Request, tail string) {
	if !f.bearer(r, f.userTok) {
		reply(w, http.StatusUnauthorized, nil)
		return
	}
	f.nextID++
	switch {
	case r.Method == http.MethodDelete:
		reply(w, http.StatusNoContent, nil)
	case tail == "access_tokens":
		reply(w, http.StatusCreated, map[string]any{"id": 5, "token": f.projTok, "expires_at": "2027-11-30"})
	case tail == "hooks":
		hook := f.onHook
		f.mu.Unlock()
		if hook != nil {
			hook()
		}
		f.mu.Lock()
		reply(w, http.StatusCreated, map[string]int{"id": f.nextID})
	default:
		reply(w, http.StatusCreated, map[string]int{"id": f.nextID})
	}
}
