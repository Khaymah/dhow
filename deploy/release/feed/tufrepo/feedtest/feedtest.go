package feedtest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/internal/safefile"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	MetadataPrefix = "/updates/"
	TargetsPrefix  = "/download/"
	PassphraseText = "abandon ability able about above absent absorb abstract"
)

func Passphrase(n int) string {
	words := tufrepo.Words()
	return strings.Join(words[n*10:n*10+9], " ")
}

type Feed struct {
	T         testing.TB
	Dir       string
	Root      []byte
	Embedded  []byte
	RootKeys  []ed25519.PrivateKey
	Targets   ed25519.PrivateKey
	Snapshot  ed25519.PrivateKey
	Timestamp ed25519.PrivateKey
	Now       time.Time

	mu       sync.Mutex
	assets   map[string][]byte
	requests []http.Header
	paths    []string
}

func key(t testing.TB) ed25519.PrivateKey {
	t.Helper()
	k, err := tufrepo.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pub(k ed25519.PrivateKey) ed25519.PublicKey {
	p, _ := k.Public().(ed25519.PublicKey)
	return p
}

func New(t testing.TB, now time.Time) *Feed {
	t.Helper()
	f := &Feed{T: t, Dir: t.TempDir(), Now: now, assets: map[string][]byte{}}
	f.RootKeys = []ed25519.PrivateKey{key(t), key(t)}
	f.Targets, f.Snapshot, f.Timestamp = key(t), key(t), key(t)
	f.Root = f.SignRoot(1, now.Add(tufrepo.RootLifetime), f.RootKeys...)
	f.Embedded = f.Root
	f.Write("1.root.json", f.Root)
	return f
}

func (f *Feed) SignRoot(version int64, expires time.Time, signers ...ed25519.PrivateKey) []byte {
	f.T.Helper()
	root, err := tufrepo.NewRoot(tufrepo.RootSpec{
		Version: version, Expires: expires, Root: []ed25519.PublicKey{pub(f.RootKeys[0]), pub(f.RootKeys[1])},
		Targets: pub(f.Targets), Snapshot: pub(f.Snapshot), Timestamp: pub(f.Timestamp),
	})
	if err != nil {
		f.T.Fatal(err)
	}
	signed, err := tufrepo.SignRoot(root, signers...)
	if err != nil {
		f.T.Fatal(err)
	}
	return signed
}

func (f *Feed) Write(name string, data []byte) {
	f.T.Helper()
	if err := tufrepo.WriteFile(f.Dir, name, data); err != nil {
		f.T.Fatal(err)
	}
}

func (f *Feed) Read(name string) []byte {
	f.T.Helper()
	data, err := safefile.ReadRegular(filepath.Join(f.Dir, name), 4<<20)
	if err != nil {
		f.T.Fatal(err)
	}
	return data
}

func (f *Feed) Dist(version string) string {
	f.T.Helper()
	dist := f.T.TempDir()
	names := []string{
		"dhow-server_" + version + "_linux_amd64.tar.gz", "dhow-runner_" + version + "_linux_amd64.tar.gz",
		"dhow_" + version + "_linux_amd64.tar.gz", "dhow-compose_" + version + ".tar.gz",
	}
	var sums strings.Builder
	for _, name := range names {
		body := []byte("archive " + name)
		if err := os.WriteFile(filepath.Join(dist, name), body, 0o600); err != nil {
			f.T.Fatal(err)
		}
		sum := sha256.Sum256(body)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		f.assets["v"+version+"/"+name] = body
	}
	if err := os.WriteFile(filepath.Join(dist, "SHA256SUMS"), []byte(sums.String()), 0o600); err != nil {
		f.T.Fatal(err)
	}
	return dist
}

func (f *Feed) Release(version string) updatefeed.Release {
	f.T.Helper()
	kind := "minor"
	rel, err := tufrepo.BuildRelease(tufrepo.BuildInput{
		Version: version, Kind: kind, Date: f.Now, DistDir: f.Dist(version),
		Image:   updatefeed.Image{Repository: "ghcr.io/khaymah/dhow", IndexDigest: "sha256:" + strings.Repeat("a", 64)},
		NotesAr: "arabic notes", NotesEn: "notes",
		Inputs: tufrepo.Inputs{Security: updatefeed.Security{Severity: "none", Advisories: []string{}}, Runner: []int{1}, Spec: []int{1}, Actions: []updatefeed.Action{}},
	})
	if err != nil {
		f.T.Fatal(err)
	}
	body, err := tufrepo.EncodeRelease(rel)
	if err != nil {
		f.T.Fatal(err)
	}
	f.assets["v"+version+"/"+updatefeed.ReleaseTargetName] = body
	add, err := tufrepo.ReleaseTargets(rel, body)
	if err != nil {
		f.T.Fatal(err)
	}
	var previous []byte
	if latest, _ := tufrepo.Latest(f.Dir, "targets"); latest > 0 {
		previous = f.Read(tufrepo.VersionedName(latest, "targets"))
	}
	unsigned, err := tufrepo.BuildTargets(previous, add, f.Now)
	if err != nil {
		f.T.Fatal(err)
	}
	signed, v, err := tufrepo.SignTargets(unsigned, f.Targets, f.Root, f.Now)
	if err != nil {
		f.T.Fatal(err)
	}
	f.Write(tufrepo.VersionedName(v, "targets"), signed)
	f.Online(f.Now)
	return rel
}

func (f *Feed) Online(now time.Time) {
	f.T.Helper()
	_, err := tufrepo.SignOnline(f.T.Context(), f.Dir, f.Embedded, tufrepo.OnlineKeys{Snapshot: f.Snapshot, Timestamp: f.Timestamp}, now)
	if err != nil {
		f.T.Fatal(err)
	}
}

func (f *Feed) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.Header.Clone())
		f.paths = append(f.paths, r.URL.RequestURI())
		f.mu.Unlock()
		w.Header().Set("Date", f.Now.UTC().Format(http.TimeFormat))
		switch {
		case strings.HasPrefix(r.URL.Path, MetadataPrefix):
			f.serveMetadata(w, r, strings.TrimPrefix(r.URL.Path, MetadataPrefix))
		case strings.HasPrefix(r.URL.Path, TargetsPrefix):
			f.mu.Lock()
			body, ok := f.assets[strings.TrimPrefix(r.URL.Path, TargetsPrefix)]
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	})
}

func (f *Feed) serveMetadata(w http.ResponseWriter, r *http.Request, name string) {
	data, err := os.ReadFile(filepath.Join(f.Dir, filepath.Base(name)))
	if err != nil || strings.Contains(name, "/") {
		http.NotFound(w, r)
		return
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(data) //nolint:gosec // a test fixture serving JSON metadata
}

func (f *Feed) SetAsset(path string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.assets[path] = body
}

func (f *Feed) Asset(path string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte(nil), f.assets[path]...)
}

func (f *Feed) Requests() ([]http.Header, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]http.Header(nil), f.requests...), append([]string(nil), f.paths...)
}

func (f *Feed) Serve() *httptest.Server {
	srv := httptest.NewServer(f.Handler())
	f.T.Cleanup(srv.Close)
	return srv
}
