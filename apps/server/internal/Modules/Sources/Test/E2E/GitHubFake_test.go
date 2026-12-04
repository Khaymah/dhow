package e2e_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	fakeAppID     = int64(910001)
	fakeAppSlug   = "dhow-test-app"
	fakeClientID  = "Iv1.fakeclientid"
	fakeRepoID    = int64(7001)
	fakeRepoName  = "acme/shop"
	fakeInstallID = int64(5501)
	publicRepoID  = int64(9001)
)

type fakeCall struct {
	Method string
	Path   string
	Query  string
	Bearer string
	Accept string
	Body   []byte
}

type fakeRun struct {
	ID         int64
	ExternalID string
	Payload    map[string]any
}

type fakeInstall struct {
	Login     string
	AccountID int64
	Type      string
	Suspended bool
	Deleted   bool
}

type fakeMember struct {
	State string
	Role  string
}

type fakeGitHub struct {
	t      *testing.T
	server *httptest.Server
	pool   *x509.CertPool
	key    *rsa.PrivateKey
	pem    string

	clientSecret  string
	webhookSecret string

	mu           sync.Mutex
	calls        []fakeCall
	installs     map[int64]*fakeInstall
	userGrants   map[string][]int64
	userIDs      map[string]int64
	members      map[string]map[string]fakeMember
	revoked      []string
	repoName     string
	repoIDs      []int64
	extraRepos   int
	userStatus   int
	memberStatus int
	zeroUserID   bool
	revokeFails  bool
	tokens       map[string]int64
	issued       int
	heads        map[string]string
	files        map[string]string
	pulls        map[int]map[string]any
	runs         []*fakeRun
	nextRun      int64
	widen        bool
	limited      bool
	down         bool
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	raw := make([]byte, n)
	_, err := rand.Read(raw)
	require.NoError(t, err)
	return hex.EncodeToString(raw)
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	f := &fakeGitHub{
		t: t, key: key, clientSecret: "cs-" + randomHex(t, 12), webhookSecret: "ws-" + randomHex(t, 16),
		installs:   map[int64]*fakeInstall{fakeInstallID: {Login: "acme", AccountID: 77, Type: "Organization"}},
		userGrants: map[string][]int64{}, userIDs: map[string]int64{}, members: map[string]map[string]fakeMember{},
		repoName: fakeRepoName, repoIDs: []int64{fakeRepoID}, tokens: map[string]int64{},
		heads: map[string]string{"refs/heads/main": sha}, files: map[string]string{},
		pulls: map[int]map[string]any{}, nextRun: 100,
	}
	f.pem = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	f.start()
	return f
}

func (f *fakeGitHub) start() {
	cert, pool := fakeCertificate(f.t)
	f.pool = pool
	f.server = httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	f.server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	f.server.StartTLS()
	f.t.Cleanup(f.server.Close)
}

func fakeCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake github"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true,
		DNSNames: []string{"api.github.com", "github.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func (f *fakeGitHub) TLS() *tls.Config {
	return &tls.Config{RootCAs: f.pool, MinVersion: tls.VersionTLS12}
}

func (f *fakeGitHub) Dial(ctx context.Context, network, _ string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, f.server.Listener.Addr().String())
}

func (f *fakeGitHub) record(r *http.Request, body []byte) fakeCall {
	c := fakeCall{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Accept: r.Header.Get("Accept"), Body: body,
		Bearer: strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "),
	}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	return c
}

func (f *fakeGitHub) Calls(method, prefix string) []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeCall
	for _, c := range f.calls {
		if c.Method == method && strings.HasPrefix(c.Path, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeGitHub) Runs() []*fakeRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*fakeRun(nil), f.runs...)
}

func (f *fakeGitHub) Set(change func(*fakeGitHub)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeGitHub) AllBearers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c.Bearer)
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	c := f.record(r, body)
	f.mu.Lock()
	down, limited := f.down, f.limited
	f.mu.Unlock()
	switch {
	case down:
		w.WriteHeader(http.StatusBadGateway)
	case limited && (strings.HasPrefix(r.URL.Path, "/repos/") || strings.HasPrefix(r.URL.Path, "/repositories/")):
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusForbidden)
	default:
		f.route(w, r, c)
	}
}

func (f *fakeGitHub) route(w http.ResponseWriter, r *http.Request, c fakeCall) {
	path := r.URL.Path
	switch {
	case r.Method == http.MethodPost && strings.HasPrefix(path, "/app-manifests/"):
		f.convert(w, path)
	case path == "/login/oauth/access_token":
		f.exchange(w, c)
	case path == "/user":
		f.currentUser(w, c)
	case strings.HasPrefix(path, "/user/memberships/orgs/"):
		f.membership(w, c, strings.TrimPrefix(path, "/user/memberships/orgs/"))
	case strings.HasPrefix(path, "/applications/") && r.Method == http.MethodDelete:
		f.revoke(w, r, c)
	case path == "/user/installations":
		f.userInstallations(w, c)
	case strings.HasPrefix(path, "/app/installations/"):
		f.appInstallation(w, r, c)
	case strings.HasPrefix(path, "/repositories/"), path == "/installation/repositories", strings.HasPrefix(path, "/repos/"):
		f.repoRoute(w, r, c)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeGitHub) convert(w http.ResponseWriter, path string) {
	code := strings.TrimSuffix(strings.TrimPrefix(path, "/app-manifests/"), "/conversions")
	if code != "good-code" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": fakeAppID, "slug": fakeAppSlug, "client_id": fakeClientID, "client_secret": f.clientSecret,
		"webhook_secret": f.webhookSecret, "pem": f.pem,
	})
}

func (f *fakeGitHub) exchange(w http.ResponseWriter, c fakeCall) {
	var in map[string]string
	_ = json.Unmarshal(c.Body, &in)
	f.mu.Lock()
	_, known := f.userGrants["user-"+in["code"]]
	f.mu.Unlock()
	if in["client_id"] != fakeClientID || in["client_secret"] != f.clientSecret || !known {
		writeJSON(w, http.StatusOK, map[string]any{"error": "bad_verification_code"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": "user-" + in["code"], "token_type": "bearer"})
}

func (f *fakeGitHub) userInstallations(w http.ResponseWriter, c fakeCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids, ok := f.userGrants[c.Bearer]
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	list := []map[string]any{}
	for _, id := range ids {
		if in := f.installs[id]; in != nil && !in.Deleted {
			list = append(list, f.installBody(id, in))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"total_count": len(list), "installations": list})
}

func (f *fakeGitHub) installBody(id int64, in *fakeInstall) map[string]any {
	out := map[string]any{"id": id, "account": map[string]any{"login": in.Login, "id": in.AccountID, "type": in.Type}, "suspended_at": nil}
	if in.Suspended {
		out["suspended_at"] = "2026-12-01T10:00:00Z"
	}
	return out
}

func (f *fakeGitHub) verifyJWT(token string) (map[string]int64, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, false
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(&f.key.PublicKey, crypto.SHA256, digest[:], sig) != nil {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, false
	}
	var claims map[string]int64
	if json.Unmarshal(raw, &claims) != nil || claims["iss"] != fakeAppID || claims["exp"] <= time.Now().Unix()-3600*24*365*5 {
		return nil, false
	}
	return claims, true
}

func (f *fakeGitHub) appInstallation(w http.ResponseWriter, r *http.Request, c fakeCall) {
	if _, ok := f.verifyJWT(c.Bearer); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/app/installations/")
	idText, tail, _ := strings.Cut(rest, "/")
	id, err := strconv.ParseInt(idText, 10, 64)
	f.mu.Lock()
	in := f.installs[id]
	f.mu.Unlock()
	if err != nil || in == nil || in.Deleted {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if tail == "" && r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, f.installBody(id, in))
		return
	}
	if tail == "access_tokens" && r.Method == http.MethodPost {
		f.mint(w, id, c.Body)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *fakeGitHub) mint(w http.ResponseWriter, id int64, body []byte) {
	var req struct {
		RepositoryIDs []int64           `json:"repository_ids"`
		Permissions   map[string]string `json:"permissions"`
	}
	_ = json.Unmarshal(body, &req)
	f.mu.Lock()
	f.issued++
	token := fmt.Sprintf("ghs_fake%d%s", f.issued, randomHex(f.t, 6))
	f.tokens[token] = id
	widen := f.widen
	listed := append([]int64(nil), f.repoIDs...)
	f.mu.Unlock()
	for _, rid := range req.RepositoryIDs {
		if !slices.Contains(listed, rid) {
			f.mu.Lock()
			delete(f.tokens, token)
			f.mu.Unlock()
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
	}
	perms := map[string]string{"contents": "read", "metadata": "read", "checks": "write", "pull_requests": "read"}
	repos := []map[string]any{{"id": fakeRepoID, "full_name": fakeRepoName}}
	if len(req.RepositoryIDs) > 0 {
		perms = map[string]string{"metadata": "read"}
		for k, v := range req.Permissions {
			perms[k] = v
		}
		repos = nil
		for _, rid := range req.RepositoryIDs {
			repos = append(repos, map[string]any{"id": rid, "full_name": fakeRepoName})
		}
		if widen {
			perms["contents"] = "write"
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token": token, "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "permissions": perms, "repositories": repos,
	})
}

func (f *fakeGitHub) currentUser(w http.ResponseWriter, c fakeCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.userGrants[c.Bearer]; !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if f.userStatus != 0 {
		w.WriteHeader(f.userStatus)
		return
	}
	id := f.userIDs[c.Bearer]
	if f.zeroUserID {
		id = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "login": "someone"})
}

func (f *fakeGitHub) membership(w http.ResponseWriter, c fakeCall, org string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.userGrants[c.Bearer]; !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if f.memberStatus != 0 {
		if f.memberStatus == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "9")
		}
		w.WriteHeader(f.memberStatus)
		return
	}
	m, ok := f.members[c.Bearer][strings.ToLower(org)]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": m.State, "role": m.Role})
}

func (f *fakeGitHub) revoke(w http.ResponseWriter, r *http.Request, c fakeCall) {
	id, secret, ok := r.BasicAuth()
	var in map[string]string
	_ = json.Unmarshal(c.Body, &in)
	if !ok || id != fakeClientID || secret != f.clientSecret || !strings.HasSuffix(r.URL.Path, "/"+fakeClientID+"/token") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	if f.revokeFails {
		f.mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	delete(f.userGrants, in["access_token"])
	f.revoked = append(f.revoked, in["access_token"])
	f.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}
