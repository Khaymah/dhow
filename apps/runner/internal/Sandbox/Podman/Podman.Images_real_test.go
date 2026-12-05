//go:build isolation

package podman

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	sandbox "github.com/Khaymah/dhow/apps/runner/internal/Sandbox"
)

const (
	realMiB     = int64(1) << 20
	realDay     = 24 * time.Hour
	realTimeout = 3 * time.Minute
	vfsStorage  = "[storage]\ndriver = \"vfs\"\ngraphroot = \"%s\"\nrunroot = \"%s\"\n"
)

type realStore struct {
	t     *testing.T
	state string
	d     *Driver
}

func newRealDriver(t *testing.T, state string, maxBytes int64, maxAge time.Duration) *Driver {
	t.Helper()
	d, err := New(context.Background(), Options{
		Config:     config.Config{StateDir: state, ImageStoreMax: maxBytes, ImageMaxAge: maxAge},
		Log:        slog.New(slog.DiscardHandler),
		AgentPath:  agentForTests(t),
		SkipChecks: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(vfsStorage, d.paths.storageDir, d.paths.runrootDir)
	if err := os.WriteFile(d.paths.storageFile, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	conf, err := os.ReadFile(d.paths.configFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("crun"); err != nil {
		conf = []byte(strings.Replace(string(conf), `runtime = "crun"`, `runtime = "runc"`, 1))
		if err := os.WriteFile(d.paths.configFile, conf, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func agentForTests(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := staticAgent(self); err != nil {
		t.Skipf("the test binary is dynamic (run with CGO_ENABLED=0): %v", err)
	}
	return self
}

func newRealStore(t *testing.T, maxBytes int64, maxAge time.Duration) *realStore {
	t.Helper()
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman is not installed")
	}
	parent := t.TempDir()
	for _, dir := range []string{parent, filepath.Dir(parent)} {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	state := filepath.Join(parent, "state")
	s := &realStore{t: t, state: state, d: newRealDriver(t, state, maxBytes, maxAge)}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = s.d.Podman(ctx, "rm", "--all", "--force")
		_, _ = s.d.Podman(ctx, "rmi", "--all", "--force")
	})
	return s
}

func (s *realStore) podman(args ...string) string {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), realTimeout)
	defer cancel()
	out, err := s.d.Podman(ctx, args...)
	if err != nil {
		s.t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func (s *realStore) build(name string, size int64) string {
	s.t.Helper()
	dir := s.t.TempDir()
	payload := make([]byte, size)
	if _, err := rand.Read(payload); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "payload"), payload, 0o600); err != nil {
		s.t.Fatal(err)
	}
	file := filepath.Join(dir, "Containerfile")
	if err := os.WriteFile(file, []byte("FROM scratch\nCOPY payload /payload\n"), 0o600); err != nil {
		s.t.Fatal(err)
	}
	s.podman("build", "--pull=never", "--network=none", "--tag", "localhost/"+name+":1", "--file", file, "--", dir)
	return s.podman("image", "inspect", "--format", "{{.Id}}", "--", "localhost/"+name+":1")
}

func (s *realStore) stampAt(id string, at time.Time) {
	s.t.Helper()
	s.podman("tag", "--", id, usedName(id, at))
}

func (s *realStore) has(id string) bool {
	s.t.Helper()
	images, err := s.d.listImages(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	for _, img := range images {
		if img.ID == id {
			return true
		}
	}
	return false
}

func TestRealPodmanPruneRemovesAnImageOlderThanTheMaxAge(t *testing.T) {
	s := newRealStore(t, 20<<30, 7*realDay)
	old := s.build("old", realMiB)
	fresh := s.build("fresh", realMiB)
	s.stampAt(old, time.Now().Add(-40*realDay))
	s.stampAt(fresh, time.Now())
	if err := s.d.pruneImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.has(old) {
		t.Fatal("the image older than the max age is still in the store")
	}
	if !s.has(fresh) {
		t.Fatal("a recently used image was removed")
	}
}

func TestRealPodmanPruneKeepsAnImageWithAContainer(t *testing.T) {
	s := newRealStore(t, 20<<30, 7*realDay)
	used := s.build("used", realMiB)
	unused := s.build("unused", realMiB)
	s.stampAt(used, time.Now().Add(-40*realDay))
	s.stampAt(unused, time.Now().Add(-40*realDay))
	s.podman("create", "--pull=never", "--network=none", "--userns=host", "--name", "keeper", "--", used, "/payload")
	if err := s.d.pruneImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !s.has(used) {
		t.Fatal("an image with a created container was removed")
	}
	if s.has(unused) {
		t.Fatal("an unused old image was kept")
	}
}

func TestRealPodmanPruneRemovesTheOldestUnusedImageFirstWhenOverTheCap(t *testing.T) {
	s := newRealStore(t, 7*realMiB, 30*realDay)
	oldest := s.build("a", 3*realMiB)
	middle := s.build("b", 3*realMiB)
	newest := s.build("c", 3*realMiB)
	now := time.Now()
	s.stampAt(oldest, now.Add(-3*realDay))
	s.stampAt(middle, now.Add(-2*realDay))
	s.stampAt(newest, now.Add(-realDay))
	if err := s.d.pruneImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.has(oldest) {
		t.Fatal("the oldest unused image was kept while the store was over the cap")
	}
	if !s.has(middle) || !s.has(newest) {
		t.Fatal("more than the oldest image was removed")
	}
}

func TestRealPodmanAPullThatDoesNotFitIsRemovedAgain(t *testing.T) {
	s := newRealStore(t, 2*realMiB, 30*realDay)
	id := s.build("big", 4*realMiB)
	s.d.pin(id)
	err := s.d.enforceImageCap(context.Background(), id)
	if !errors.Is(err, sandbox.ErrImageStoreFull) {
		t.Fatalf("got %v, want ErrImageStoreFull", err)
	}
	s.d.unpin(id)
	s.d.removeUnpinned(context.Background(), id)
	if s.has(id) {
		t.Fatal("the image that does not fit is still in the store")
	}
}

func TestRealPodmanTheLastUsedStampSurvivesANewDriver(t *testing.T) {
	s := newRealStore(t, 20<<30, 7*realDay)
	id := s.build("kept", realMiB)
	stamp := time.Now().Add(-3 * realDay).Truncate(time.Second)
	s.stampAt(id, stamp)
	again := newRealDriver(t, s.state, 20<<30, 7*realDay)
	images, err := again.listImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, img := range images {
		if img.ID != id {
			continue
		}
		got, ok := lastUsed(img)
		if !ok || !got.Equal(stamp) {
			t.Fatalf("last used after a restart is %v (found %v), want %v", got, ok, stamp)
		}
		return
	}
	t.Fatal("the image is gone after a restart")
}
