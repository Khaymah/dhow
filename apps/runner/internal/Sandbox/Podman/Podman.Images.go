package podman

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	sandbox "github.com/Khaymah/dhow/apps/runner/internal/Sandbox"
)

const (
	usedRepoPrefix = "localhost/dhow-used/"
)

var ErrImageLimits = errors.New("the image store limits are not set, so nothing is pruned")

type storedImage struct {
	ID         string   `json:"Id"`
	Size       int64    `json:"Size"`
	Names      []string `json:"Names"`
	Containers int      `json:"Containers"`
}

type prunePlan struct {
	stamp  []string
	remove []string
}

func usedName(id string, at time.Time) string {
	return usedRepoPrefix + id + ":" + strconv.FormatInt(at.Unix(), 10)
}

func lastUsed(img storedImage) (time.Time, bool) {
	var best time.Time
	found := false
	prefix := usedRepoPrefix + img.ID + ":"
	for _, name := range img.Names {
		stamp, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		secs, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil || secs < 0 {
			continue
		}
		if at := time.Unix(secs, 0); !found || at.After(best) {
			best, found = at, true
		}
	}
	return best, found
}

func totalSize(images []storedImage) int64 {
	var total int64
	for _, img := range images {
		total += img.Size
	}
	return total
}

func planPrune(images []storedImage, protected func(storedImage) bool, now time.Time, maxAge time.Duration, maxBytes int64) prunePlan {
	type candidate struct {
		img  storedImage
		used time.Time
	}
	var plan prunePlan
	var cands []candidate
	total := totalSize(images)
	for _, img := range images {
		if protected(img) {
			continue
		}
		if len(img.Names) == 0 {
			plan.remove = append(plan.remove, img.ID)
			total -= img.Size
			continue
		}
		used, ok := lastUsed(img)
		if !ok {
			plan.stamp = append(plan.stamp, img.ID)
			used = now
		}
		cands = append(cands, candidate{img: img, used: used})
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].used.Before(cands[j].used) })
	removed := map[string]bool{}
	drop := func(c candidate) {
		removed[c.img.ID] = true
		plan.remove = append(plan.remove, c.img.ID)
		total -= c.img.Size
	}
	for _, c := range cands {
		if now.Sub(c.used) > maxAge {
			drop(c)
		}
	}
	for _, c := range cands {
		if total <= maxBytes {
			break
		}
		if !removed[c.img.ID] {
			drop(c)
		}
	}
	return plan
}

func (d *Driver) listImages(ctx context.Context) ([]storedImage, error) {
	out, err := d.runner().run(ctx, "images", "--format", "json")
	if err != nil {
		return nil, err
	}
	var images []storedImage
	if err := json.Unmarshal(out, &images); err != nil {
		return nil, fmt.Errorf("decode the image list: %w", err)
	}
	return mergeImages(images), nil
}

func mergeImages(images []storedImage) []storedImage {
	index := map[string]int{}
	merged := make([]storedImage, 0, len(images))
	for _, img := range images {
		at, seen := index[img.ID]
		if !seen {
			index[img.ID] = len(merged)
			merged = append(merged, img)
			continue
		}
		have := &merged[at]
		for _, name := range img.Names {
			if !slices.Contains(have.Names, name) {
				have.Names = append(have.Names, name)
			}
		}
		have.Size = max(have.Size, img.Size)
		have.Containers = max(have.Containers, img.Containers)
	}
	return merged
}

func (d *Driver) containerImages(ctx context.Context) ([]string, error) {
	out, err := d.runner().run(ctx, "ps", "--all", "--no-trunc", "--format", "{{.ImageID}}")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

func (d *Driver) pin(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pinned == nil {
		d.pinned = map[string]int{}
	}
	d.pinned[id]++
}

func (d *Driver) unpin(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pinned[id] <= 1 {
		delete(d.pinned, id)
		return
	}
	d.pinned[id]--
}

func (d *Driver) isPinned(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pinned[id] > 0
}

func (d *Driver) stampImage(ctx context.Context, img storedImage, now time.Time) error {
	target := usedName(img.ID, now)
	r := d.runner()
	if _, err := r.run(ctx, "tag", "--", img.ID, target); err != nil {
		return err
	}
	for _, name := range img.Names {
		if strings.HasPrefix(name, usedRepoPrefix+img.ID+":") && name != target {
			if _, err := r.run(ctx, "untag", "--", img.ID, name); err != nil {
				d.log.Warn("could not remove an old last-used tag", "error", err.Error())
			}
		}
	}
	return nil
}

func (d *Driver) pruneImages(ctx context.Context) error {
	if d.skipPull {
		return nil
	}
	if d.maxBytes <= 0 || d.maxAge <= 0 {
		return ErrImageLimits
	}
	d.store.Lock()
	defer d.store.Unlock()
	images, err := d.listImages(ctx)
	if err != nil {
		return fmt.Errorf("list the images: %w", err)
	}
	ids, err := d.containerImages(ctx)
	if err != nil {
		return fmt.Errorf("list the images that containers use: %w", err)
	}
	protected := func(img storedImage) bool {
		if img.Containers > 0 || d.isPinned(img.ID) {
			return true
		}
		for _, id := range ids {
			if strings.HasPrefix(img.ID, id) || strings.HasPrefix(id, img.ID) {
				return true
			}
		}
		return false
	}
	now := time.Now()
	plan := planPrune(images, protected, now, d.maxAge, d.maxBytes)
	byID := map[string]storedImage{}
	for _, img := range images {
		byID[img.ID] = img
	}
	for _, id := range plan.stamp {
		if err := d.stampImage(ctx, byID[id], now); err != nil {
			d.log.Warn("could not record when an image was first seen", "error", err.Error())
		}
	}
	for _, id := range plan.remove {
		if err := d.removeImage(ctx, id); err != nil {
			d.log.Warn("could not remove an unused image", "error", err.Error())
		}
	}
	return nil
}

func (d *Driver) acquireImage(ctx context.Context, image, authFile string) (string, map[string]string, error) {
	if d.skipPull {
		return d.pull(ctx, image, authFile)
	}
	if err := d.pruneImages(ctx); err != nil {
		d.log.Warn("could not prune the image store before a pull", "error", err.Error())
	}
	d.store.RLock()
	id, labels, err := d.pull(ctx, image, authFile)
	if err == nil {
		d.pin(id)
	}
	d.store.RUnlock()
	if err != nil {
		return "", nil, err
	}
	if err := d.enforceImageCap(ctx, id); err != nil {
		d.unpin(id)
		d.removeUnpinned(ctx, id)
		return "", nil, err
	}
	return id, labels, nil
}

func (d *Driver) enforceImageCap(ctx context.Context, id string) error {
	images, err := d.listImages(ctx)
	if err != nil {
		return fmt.Errorf("measure the image store: %w", err)
	}
	for _, img := range images {
		if img.ID == id {
			if err := d.stampImage(ctx, img, time.Now()); err != nil {
				d.log.Warn("could not record when an image was used", "error", err.Error())
			}
		}
	}
	if totalSize(images) <= d.maxBytes {
		return nil
	}
	if err := d.pruneImages(ctx); err != nil {
		return fmt.Errorf("prune the image store: %w", err)
	}
	images, err = d.listImages(ctx)
	if err != nil {
		return fmt.Errorf("measure the image store: %w", err)
	}
	if used := totalSize(images); used > d.maxBytes {
		return fmt.Errorf("%w: %d bytes in the store, %d allowed", sandbox.ErrImageStoreFull, used, d.maxBytes)
	}
	return nil
}

func (d *Driver) removeUnpinned(ctx context.Context, id string) {
	d.store.Lock()
	defer d.store.Unlock()
	if d.isPinned(id) {
		return
	}
	if err := d.removeImage(ctx, id); err != nil {
		d.log.Warn("could not remove an image that does not fit", "error", err.Error())
	}
}

func (d *Driver) removeImage(ctx context.Context, id string) error {
	r := d.runner()
	if _, err := r.run(ctx, "untag", "--", id); err != nil {
		return err
	}
	_, err := r.run(ctx, "rmi", "--", id)
	return err
}
