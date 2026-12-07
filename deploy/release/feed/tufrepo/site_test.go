package tufrepo_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo/feedtest"
)

func docsTree(t *testing.T, marker string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"index.html": marker, "ar/install.html": marker, "en/install.html": marker, ".nojekyll": ""} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
	return dir
}

func assemble(t *testing.T, feed *feedtest.Feed, docs string, now time.Time) (string, tufrepo.SiteReport, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "pages")
	report, err := tufrepo.Assemble(context.Background(), tufrepo.SiteOptions{Docs: docs, Meta: feed.Dir, Out: out, Root: feed.Root, Now: now})
	return out, report, err
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestPublishingDocsKeepsTheUpdatesAndRefreshingTheTimestampKeepsTheDocs(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")

	site, report, err := assemble(t, feed, docsTree(t, "docs one"), start)
	require.NoError(t, err)
	assert.True(t, report.MetaIncluded)
	assert.Equal(t, "docs one", read(t, filepath.Join(site, "index.html")))
	timestampOne := read(t, filepath.Join(site, "updates", "timestamp.json"))
	assert.NotEmpty(t, timestampOne)
	assert.FileExists(t, filepath.Join(site, "updates", "1.root.json"))
	assert.FileExists(t, filepath.Join(site, "updates", "1.targets.json"))
	assert.FileExists(t, filepath.Join(site, "updates", "1.snapshot.json"))

	site, _, err = assemble(t, feed, docsTree(t, "docs two"), start)
	require.NoError(t, err)
	assert.Equal(t, "docs two", read(t, filepath.Join(site, "ar", "install.html")))
	assert.Equal(t, timestampOne, read(t, filepath.Join(site, "updates", "timestamp.json")), "publishing docs must not touch the updates")

	feed.Online(start.Add(7 * 24 * time.Hour))
	site, _, err = assemble(t, feed, docsTree(t, "docs two"), start.Add(7*24*time.Hour))
	require.NoError(t, err)
	assert.NotEqual(t, timestampOne, read(t, filepath.Join(site, "updates", "timestamp.json")))
	assert.Equal(t, "docs two", read(t, filepath.Join(site, "index.html")))
	assert.Equal(t, "docs two", read(t, filepath.Join(site, "en", "install.html")))
	assert.FileExists(t, filepath.Join(site, ".nojekyll"))
	assert.FileExists(t, filepath.Join(site, "updates", "2.snapshot.json"))
}

func TestTheSiteKeepsOnlyTheVersionsTheTimestampPointsTo(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	for week := 1; week <= 5; week++ {
		feed.Online(start.Add(time.Duration(week) * time.Hour))
	}
	site, report, err := assemble(t, feed, docsTree(t, "d"), start.Add(6*time.Hour))
	require.NoError(t, err)
	assert.NoFileExists(t, filepath.Join(site, "updates", "1.snapshot.json"))
	assert.NoFileExists(t, filepath.Join(site, "updates", "3.snapshot.json"))
	assert.NoFileExists(t, filepath.Join(site, "updates", "4.snapshot.json"))
	assert.FileExists(t, filepath.Join(site, "updates", "6.snapshot.json"))
	assert.Contains(t, report.MetaFiles, "timestamp.json")
}

func TestOnlyMetadataFilesAreCopiedAndTheRestIsReported(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	feed.Write("root-1.key", []byte("never publish this"))
	feed.Write("README.md", []byte("hello"))
	site, report, err := assemble(t, feed, docsTree(t, "d"), start)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"root-1.key", "README.md"}, report.Skipped)
	assert.NoFileExists(t, filepath.Join(site, "updates", "root-1.key"))
	assert.NoFileExists(t, filepath.Join(site, "updates", "README.md"))
}

func TestTheSiteWithoutMetadataIsJustTheDocs(t *testing.T) {
	out := filepath.Join(t.TempDir(), "pages")
	report, err := tufrepo.Assemble(context.Background(), tufrepo.SiteOptions{Docs: docsTree(t, "d"), Out: out, Now: start})
	require.NoError(t, err)
	assert.False(t, report.MetaIncluded)
	assert.NoDirExists(t, filepath.Join(out, "updates"))
}

func TestTheSiteRefusesWhatWouldBreakTheUpdates(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")

	reserved := docsTree(t, "d")
	require.NoError(t, os.MkdirAll(filepath.Join(reserved, "updates"), 0o755))
	_, _, err := assemble(t, feed, reserved, start)
	assert.ErrorIs(t, err, tufrepo.ErrReserved)

	linked := docsTree(t, "d")
	require.NoError(t, os.Symlink("/etc/passwd", filepath.Join(linked, "leak.html")))
	_, _, err = assemble(t, feed, linked, start)
	assert.ErrorIs(t, err, tufrepo.ErrSite)

	broken := feedtest.New(t, start)
	broken.Release("1.0.0")
	require.NoError(t, os.Remove(filepath.Join(broken.Dir, "timestamp.json")))
	_, _, err = assemble(t, broken, docsTree(t, "d"), start)
	assert.ErrorIs(t, err, tufrepo.ErrSite)

	forged := feedtest.New(t, start)
	forged.Release("1.0.0")
	other := feedtest.New(t, start)
	other.Release("1.0.0")
	forged.Write("timestamp.json", other.Read("timestamp.json"))
	_, _, err = assemble(t, forged, docsTree(t, "d"), start)
	assert.ErrorIs(t, err, tufrepo.ErrSite)

	out := filepath.Join(t.TempDir(), "pages")
	require.NoError(t, os.MkdirAll(out, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(out, "old.html"), []byte("x"), 0o600))
	_, err = tufrepo.Assemble(context.Background(), tufrepo.SiteOptions{Docs: docsTree(t, "d"), Out: out, Now: start})
	assert.ErrorIs(t, err, tufrepo.ErrNotEmpty)
}

func TestAnExpiredFeedIsStillPublishedWithTheDocs(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	site, report, err := assemble(t, feed, docsTree(t, "d"), start.Add(30*24*time.Hour))
	require.NoError(t, err)
	assert.True(t, report.MetaExpired)
	assert.FileExists(t, filepath.Join(site, "updates", "timestamp.json"))
	assert.FileExists(t, filepath.Join(site, "index.html"))
}
