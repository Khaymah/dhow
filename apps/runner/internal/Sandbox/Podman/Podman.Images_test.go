package podman

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sandbox "github.com/Khaymah/dhow/apps/runner/internal/Sandbox"
)

const (
	gib    = int64(1) << 30
	idOld  = "1111111111111111111111111111111111111111111111111111111111111111"
	idMid  = "2222222222222222222222222222222222222222222222222222222222222222"
	idNew  = "3333333333333333333333333333333333333333333333333333333333333333"
	idBusy = "4444444444444444444444444444444444444444444444444444444444444444"
	idNone = "5555555555555555555555555555555555555555555555555555555555555555"
)

func stamped(id string, at time.Time, size int64) storedImage {
	return storedImage{ID: id, Size: size, Names: []string{usedName(id, at)}}
}

func TestPlanPruneRemovesByAgeThenBySize(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	day := 24 * time.Hour
	cases := []struct {
		name      string
		images    []storedImage
		protected map[string]bool
		maxAge    time.Duration
		maxBytes  int64
		remove    []string
		stamp     []string
	}{
		{
			name:     "nothing to do under both limits",
			images:   []storedImage{stamped(idOld, now.Add(-day), gib), stamped(idNew, now, gib)},
			maxAge:   7 * day,
			maxBytes: 10 * gib,
		},
		{
			name:     "an image unused for longer than the max age goes",
			images:   []storedImage{stamped(idOld, now.Add(-8*day), gib), stamped(idNew, now, gib)},
			maxAge:   7 * day,
			maxBytes: 10 * gib,
			remove:   []string{idOld},
		},
		{
			name:     "the oldest go first when the store is over the cap",
			images:   []storedImage{stamped(idNew, now, 4*gib), stamped(idOld, now.Add(-3*day), 4*gib), stamped(idMid, now.Add(-day), 4*gib)},
			maxAge:   7 * day,
			maxBytes: 9 * gib,
			remove:   []string{idOld},
		},
		{
			name:     "removal stops as soon as the store fits",
			images:   []storedImage{stamped(idOld, now.Add(-3*day), 2*gib), stamped(idMid, now.Add(-2*day), 2*gib), stamped(idNew, now, 2*gib)},
			maxAge:   7 * day,
			maxBytes: 4 * gib,
			remove:   []string{idOld},
		},
		{
			name:      "a protected image is never removed even when over the cap and old",
			images:    []storedImage{stamped(idBusy, now.Add(-30*day), 8*gib), stamped(idNew, now, 8*gib)},
			protected: map[string]bool{idBusy: true},
			maxAge:    7 * day,
			maxBytes:  4 * gib,
			remove:    []string{idNew},
		},
		{
			name:     "an image with a container is never removed",
			images:   []storedImage{{ID: idBusy, Size: 8 * gib, Containers: 1, Names: []string{usedName(idBusy, now.Add(-30*day))}}},
			maxAge:   7 * day,
			maxBytes: gib,
		},
		{
			name:     "an image with no name and no container is removed at once",
			images:   []storedImage{{ID: idNone, Size: gib}},
			maxAge:   7 * day,
			maxBytes: 10 * gib,
			remove:   []string{idNone},
		},
		{
			name:     "an image never seen before is stamped, not removed",
			images:   []storedImage{{ID: idNone, Size: gib, Names: []string{"registry.example.com/app@sha256:aa"}}},
			maxAge:   7 * day,
			maxBytes: 10 * gib,
			stamp:    []string{idNone},
		},
		{
			name:     "an unreadable stamp counts as never seen",
			images:   []storedImage{{ID: idNone, Size: gib, Names: []string{usedRepoPrefix + idNone + ":soon"}}},
			maxAge:   7 * day,
			maxBytes: 10 * gib,
			stamp:    []string{idNone},
		},
		{
			name:     "the newest stamp wins when an image has two",
			images:   []storedImage{{ID: idOld, Size: gib, Names: []string{usedName(idOld, now.Add(-30*day)), usedName(idOld, now)}}},
			maxAge:   7 * day,
			maxBytes: 10 * gib,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := planPrune(c.images, func(img storedImage) bool { return img.Containers > 0 || c.protected[img.ID] }, now, c.maxAge, c.maxBytes)
			if !slices.Equal(plan.remove, c.remove) {
				t.Fatalf("remove %v, want %v", plan.remove, c.remove)
			}
			if !slices.Equal(plan.stamp, c.stamp) {
				t.Fatalf("stamp %v, want %v", plan.stamp, c.stamp)
			}
		})
	}
}

type podmanStub struct {
	dir    string
	images string
	ps     string
}

func (s podmanStub) write(t *testing.T) string {
	t.Helper()
	script := filepath.Join(s.dir, "podman")
	body := "#!/bin/sh\n" +
		"echo \"$@\" >> " + filepath.Join(s.dir, "calls") + "\n" +
		"case \"$1\" in\n" +
		"images) cat " + filepath.Join(s.dir, "images.json") + " ;;\n" +
		"ps) cat " + filepath.Join(s.dir, "ps.txt") + " ;;\n" +
		"esac\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "images.json"), []byte(s.images), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "ps.txt"), []byte(s.ps), 0o600); err != nil {
		t.Fatal(err)
	}
	return script
}

func (s podmanStub) calls(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(s.dir, "calls"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func TestPruneRunsPodmanAsArgvAndSparesImagesInUse(t *testing.T) {
	old := time.Now().Add(-40 * 24 * time.Hour)
	images := `[{"Id":"` + idOld + `","Size":1073741824,"Names":["` + usedName(idOld, old) + `"],"Containers":0},` +
		`{"Id":"` + idBusy + `","Size":1073741824,"Names":["` + usedName(idBusy, old) + `"],"Containers":0},` +
		`{"Id":"` + idMid + `","Size":1073741824,"Names":["` + usedName(idMid, old) + `"],"Containers":0}]`
	stub := podmanStub{dir: t.TempDir(), images: images, ps: idBusy[:12] + "\n"}
	d := &Driver{binary: stub.write(t), log: slog.New(slog.DiscardHandler), maxBytes: 20 * gib, maxAge: 7 * 24 * time.Hour}
	d.pin(idMid)
	if err := d.pruneImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	var removed []string
	for _, call := range stub.calls(t) {
		if rest, ok := strings.CutPrefix(call, "rmi -- "); ok {
			removed = append(removed, rest)
		}
	}
	if !slices.Equal(removed, []string{idOld}) {
		t.Fatalf("removed %v, want only the unused old image", removed)
	}
}

func TestAPullThatDoesNotFitAfterPruningFailsWithStoreFull(t *testing.T) {
	now := time.Now()
	images := `[{"Id":"` + idNew + `","Size":3221225472,"Names":["` + usedName(idNew, now) + `"],"Containers":0}]`
	stub := podmanStub{dir: t.TempDir(), images: images}
	d := &Driver{binary: stub.write(t), log: slog.New(slog.DiscardHandler), maxBytes: 2 * gib, maxAge: 7 * 24 * time.Hour}
	d.pin(idNew)
	err := d.enforceImageCap(context.Background(), idNew)
	if !errors.Is(err, sandbox.ErrImageStoreFull) {
		t.Fatalf("got %v, want ErrImageStoreFull", err)
	}
}

func TestAPullThatFitsIsStampedAndKept(t *testing.T) {
	images := `[{"Id":"` + idNew + `","Size":1073741824,"Names":[],"Containers":0}]`
	stub := podmanStub{dir: t.TempDir(), images: images}
	d := &Driver{binary: stub.write(t), log: slog.New(slog.DiscardHandler), maxBytes: 2 * gib, maxAge: 7 * 24 * time.Hour}
	d.pin(idNew)
	if err := d.enforceImageCap(context.Background(), idNew); err != nil {
		t.Fatal(err)
	}
	var tagged bool
	for _, call := range stub.calls(t) {
		tagged = tagged || strings.HasPrefix(call, "tag -- "+idNew+" "+usedRepoPrefix+idNew+":")
		if strings.HasPrefix(call, "rmi") {
			t.Fatalf("an image that fits was removed: %s", call)
		}
	}
	if !tagged {
		t.Fatal("the image was not stamped with its last-used time")
	}
}

func TestMergeImagesCountsAnImageListedPerNameOnce(t *testing.T) {
	listed := []storedImage{
		{ID: idOld, Size: gib, Names: []string{"a:1", "b:1"}},
		{ID: idOld, Size: gib, Names: []string{"b:1", "c:1"}, Containers: 1},
		{ID: idNew, Size: 2 * gib, Names: []string{"d:1"}},
	}
	merged := mergeImages(listed)
	if len(merged) != 2 || totalSize(merged) != 3*gib {
		t.Fatalf("got %d images of %d bytes, want 2 of %d", len(merged), totalSize(merged), 3*gib)
	}
	if !slices.Equal(merged[0].Names, []string{"a:1", "b:1", "c:1"}) || merged[0].Containers != 1 {
		t.Fatalf("names or containers not merged: %+v", merged[0])
	}
}
