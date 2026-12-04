package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo/feedtest"
)

var start = time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)

type outcome struct {
	code   int
	stdout string
	stderr string
}

func execute(t *testing.T, stdin string, now time.Time, args ...string) outcome {
	t.Helper()
	var stdout, stderr bytes.Buffer
	e := env{
		stdin: strings.NewReader(stdin), stdout: &stdout, stderr: &stderr, now: func() time.Time { return now },
		prompt: func(string) (string, error) { return feedtest.PassphraseText, nil },
	}
	code := run(context.Background(), args, e)
	return outcome{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func TestUsageErrorsExitWithTwo(t *testing.T) {
	for _, args := range [][]string{nil, {"nope"}, {"keys"}, {"keys", "rotate"}, {"build"}, {"sign-online", "-meta", "x"}, {"site", "extra"}} {
		got := execute(t, "", start, args...)
		assert.Equal(t, 2, got.code, "%v: %s", args, got.stderr)
	}
}

func TestTheCeremonyAndTheWholeReleaseFlow(t *testing.T) {
	work := t.TempDir()
	usb := filepath.Join(work, "usb")
	phrase := writeFile(t, work, "phrase.txt", feedtest.PassphraseText+"\n")

	weak := writeFile(t, work, "weak.txt", "only three words\n")
	assert.Equal(t, 1, execute(t, "", start, "keys", "init", "-out", filepath.Join(work, "weak"), "-passphrase-file", weak, "-work-factor", "15").code)

	got := execute(t, "", start, "keys", "init", "-out", usb, "-passphrase-file", phrase, "-work-factor", "15")
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "1.root.json")
	assert.NotContains(t, got.stdout+got.stderr, feedtest.PassphraseText)
	root := filepath.Join(usb, "1.root.json")
	assert.Equal(t, 0, execute(t, "", start, "check-root", "-root", root).code)

	testUSB := filepath.Join(work, "test-usb")
	require.Equal(t, 0, execute(t, "", start, "keys", "init", "-out", testUSB, "-passphrase-file", phrase, "-work-factor", "15", "-test-root").code)
	refused := execute(t, "", start, "check-root", "-root", filepath.Join(testUSB, "1.root.json"))
	assert.Equal(t, 1, refused.code)
	assert.Contains(t, refused.stderr, "test root")

	dist := feedtest.New(t, start).Dist("1.0.0")
	notesAr := writeFile(t, work, "ar.md", "# t\n\n## Highlights\n- first change\n\n## Other\n- no\n")
	notesEn := writeFile(t, work, "en.md", "# t\n\n## Highlights\n- first change\n")
	meta := filepath.Join(work, "meta")
	out := filepath.Join(work, "out")
	buildArgs := []string{
		"build", "-tag", "v1.0.0", "-kind", "initial", "-dist", dist, "-image-repository", "ghcr.io/khaymah/dhow",
		"-image-digest", "sha256:" + strings.Repeat("e", 64), "-notes-ar", notesAr, "-notes-en", notesEn,
		"-date", "2026-12-01T09:00:00Z", "-out", out,
	}
	got = execute(t, "", start, buildArgs...)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "targets version 1")
	assert.Contains(t, got.stdout, "v1.0.0/dhow-release.json")
	assert.FileExists(t, filepath.Join(out, "dhow-release.json"))

	signArgs := []string{"sign-targets", "-in", filepath.Join(out, unsignedName), "-key", filepath.Join(usb, tufrepo.TargetsKey), "-root", root, "-out", meta, "-passphrase-file", phrase}
	declined := execute(t, "no\n", start, signArgs...)
	assert.Equal(t, 1, declined.code)
	assert.NoFileExists(t, filepath.Join(meta, "1.targets.json"))
	assert.Equal(t, 1, execute(t, "", start, signArgs...).code)
	got = execute(t, "yes\n", start, signArgs...)
	require.Equal(t, 0, got.code, got.stderr)
	assert.FileExists(t, filepath.Join(meta, "1.targets.json"))

	wrongPhrase := writeFile(t, work, "wrong.txt", "one two three four five six seven\n")
	assert.Equal(t, 1, execute(t, "yes\n", start, append(signArgs[:len(signArgs)-1:len(signArgs)-1], wrongPhrase)...).code)

	writeFile(t, meta, "1.root.json", readFile(t, root))
	online := []string{"sign-online", "-meta", meta, "-snapshot-key", filepath.Join(usb, "online", "snapshot.key"), "-timestamp-key", filepath.Join(usb, "online", "timestamp.key"), "-root", root}
	got = execute(t, "", start, online...)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "timestamp=1")

	pages := filepath.Join(work, "pages")
	docs := filepath.Join(work, "docs")
	writeFile(t, docs, "index.html", "hello")
	got = execute(t, "", start, "site", "-docs", docs, "-meta", meta, "-out", pages, "-root", root)
	require.Equal(t, 0, got.code, got.stderr)
	assert.FileExists(t, filepath.Join(pages, "updates", "timestamp.json"))
	assert.FileExists(t, filepath.Join(pages, "index.html"))

	issue := filepath.Join(work, "issue.md")
	got = execute(t, "", start.Add(24*time.Hour), "check-expiry", "-meta", meta, "-issue-file", issue)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "low=false")
	assert.NoFileExists(t, issue)
	got = execute(t, "", start.Add(6*24*time.Hour), "check-expiry", "-meta", meta, "-issue-file", issue)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "low=true\nresign=true")
	assert.Contains(t, readFile(t, issue), "close to its expiry")

	got = execute(t, "", start, "monitor", "-meta", meta, "-list", "-root", root)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Equal(t, "v1.0.0\n", got.stdout)
	sums := filepath.Join(work, "sums")
	writeFile(t, sums, "v1.0.0/SHA256SUMS", readFile(t, filepath.Join(dist, "SHA256SUMS")))
	got = execute(t, "", start, "monitor", "-meta", meta, "-sums-dir", sums, "-root", root)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "mismatch=false")
	writeFile(t, sums, "v1.0.0/SHA256SUMS", strings.Replace(readFile(t, filepath.Join(sums, "v1.0.0", "SHA256SUMS")), "a", "b", 1))
	got = execute(t, "", start, "monitor", "-meta", meta, "-sums-dir", sums, "-issue-file", issue, "-root", root)
	assert.Equal(t, 1, got.code)
	assert.Contains(t, readFile(t, issue), "does not agree")

	renewed := execute(t, "yes\n", start.Add(100*24*time.Hour), "sign-targets", "-renew-from", meta, "-key", filepath.Join(usb, tufrepo.TargetsKey), "-root", root, "-out", meta, "-passphrase-file", phrase)
	require.Equal(t, 0, renewed.code, renewed.stderr)
	assert.FileExists(t, filepath.Join(meta, "2.targets.json"))
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestTheSecondBuildOfTheSameReleaseIsRefused(t *testing.T) {
	work := t.TempDir()
	feed := feedtest.New(t, start)
	feed.Release("1.0.0")
	dist := feed.Dist("1.0.0")
	notes := writeFile(t, work, "notes.md", "## Highlights\n- x\n")
	got := execute(t, "", start, "build", "-tag", "v1.0.0", "-kind", "patch", "-dist", dist, "-image-repository", "ghcr.io/khaymah/dhow",
		"-image-digest", "sha256:"+strings.Repeat("e", 64), "-notes-ar", notes, "-notes-en", notes, "-date", "2026-12-01T09:00:00Z", "-meta", feed.Dir, "-out", filepath.Join(work, "out"))
	assert.Equal(t, 1, got.code)
	assert.Contains(t, got.stderr, "already in the feed")
}

func TestBuildRefusesBadInputs(t *testing.T) {
	work := t.TempDir()
	dist := feedtest.New(t, start).Dist("1.0.0")
	notes := writeFile(t, work, "notes.md", "## Highlights\n- <b>x</b>\n")
	base := []string{"build", "-tag", "v1.0.0", "-kind", "patch", "-dist", dist, "-image-repository", "ghcr.io/khaymah/dhow", "-image-digest", "sha256:" + strings.Repeat("e", 64), "-notes-ar", notes, "-notes-en", notes, "-date", "2026-12-01T09:00:00Z", "-out", filepath.Join(work, "out")}
	assert.Equal(t, 1, execute(t, "", start, base...).code, "html in the notes")

	clean := writeFile(t, work, "clean.md", "## Highlights\n- x\n")
	withClean := append([]string(nil), base...)
	for i, arg := range withClean {
		if arg == notes {
			withClean[i] = clean
		}
	}
	assert.Equal(t, 0, execute(t, "", start, withClean...).code)

	badKind := append([]string(nil), withClean...)
	badKind[4] = "gigantic"
	badKind[len(badKind)-1] = filepath.Join(work, "out2")
	assert.Equal(t, 1, execute(t, "", start, badKind...).code)

	badDate := append([]string(nil), withClean...)
	badDate[len(badDate)-3] = "yesterday"
	assert.Equal(t, 2, execute(t, "", start, badDate...).code)
}
