package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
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
	for _, args := range [][]string{nil, {"nope"}, {"keys"}, {"keys", "rotate"}, {"keys", "rotate-root"}, {"build"}, {"sign-online", "-meta", "x"}, {"site", "extra"}} {
		got := execute(t, "", start, args...)
		assert.Equal(t, 2, got.code, "%v: %s", args, got.stderr)
	}
}

func phraseFiles(t *testing.T, dir string) string {
	t.Helper()
	paths := make([]string, 0, 4)
	for i := 1; i <= 4; i++ {
		paths = append(paths, writeFile(t, dir, "phrase"+strconv.Itoa(i)+".txt", feedtest.Passphrase(i)+"\n"))
	}
	return strings.Join(paths, ",")
}

func sticks(work, prefix string) string {
	return strings.Join([]string{filepath.Join(work, prefix+"-a"), filepath.Join(work, prefix+"-b"), filepath.Join(work, prefix+"-c")}, ",")
}

func TestTheCeremonyRefusesWeakSettingsAndMarksATestRoot(t *testing.T) {
	work := t.TempDir()
	phrases := phraseFiles(t, work)
	weak := writeFile(t, work, "weak.txt", "only three words\n")
	weakList := strings.Join([]string{weak, weak, weak, weak}, ",")
	assert.Equal(t, 1, execute(t, "", start, "keys", "init", "-out", filepath.Join(work, "weak"), "-root-dirs", sticks(work, "w"), "-passphrase-files", weakList, "-work-factor", "15").code)
	one := execute(t, "", start, "keys", "init", "-out", filepath.Join(work, "one"), "-root-dirs", sticks(work, "o"), "-root-threshold", "1", "-passphrase-files", phrases, "-work-factor", "15")
	assert.Equal(t, 1, one.code)
	assert.Contains(t, one.stderr, "threshold")
	assert.Equal(t, 2, execute(t, "", start, "keys", "init", "-out", filepath.Join(work, "x")).code)
	testUSB := filepath.Join(work, "test-usb")
	require.Equal(t, 0, execute(t, "", start, "keys", "init", "-out", testUSB, "-root-dirs", sticks(work, "tstick"), "-root-threshold", "1", "-passphrase-files", phrases, "-work-factor", "15", "-test-root").code)
	refused := execute(t, "", start, "check-root", "-root", filepath.Join(testUSB, "1.root.json"))
	assert.Equal(t, 1, refused.code)
	assert.Contains(t, refused.stderr, "test root")
}

func TestTheCeremonyAndTheWholeReleaseFlow(t *testing.T) {
	work := t.TempDir()
	usb := filepath.Join(work, "usb")
	phrases := phraseFiles(t, work)
	phrase := filepath.Join(work, "phrase4.txt")

	got := execute(t, "", start, "keys", "init", "-out", usb, "-root-dirs", sticks(work, "stick"), "-passphrase-files", phrases, "-work-factor", "15")
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "1.root.json")
	assert.NotContains(t, got.stdout+got.stderr, feedtest.PassphraseText)
	assert.FileExists(t, filepath.Join(work, "stick-b", "root-2.key.age"))
	root := filepath.Join(usb, "1.root.json")
	assert.Equal(t, 0, execute(t, "", start, "check-root", "-root", root).code)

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
	buildArgs = append(buildArgs, "-root", root)
	got = execute(t, "", start, buildArgs...)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "targets version 1")
	assert.Contains(t, got.stdout, "v1.0.0/dhow-release.json")
	assert.FileExists(t, filepath.Join(out, "dhow-release.json"))

	signArgs := []string{"sign-targets", "-expect-version", "0", "-in", filepath.Join(out, unsignedName), "-release", filepath.Join(out, "dhow-release.json"), "-previous", meta, "-key", filepath.Join(usb, tufrepo.TargetsKey), "-root", root, "-out", meta, "-passphrase-file", phrase}
	declined := execute(t, "no\n", start, signArgs...)
	assert.Equal(t, 1, declined.code)
	assert.NoFileExists(t, filepath.Join(meta, "1.targets.json"))
	assert.Equal(t, 1, execute(t, "", start, signArgs...).code)
	got = execute(t, "yes\n", start, signArgs...)
	require.Equal(t, 0, got.code, got.stderr)
	assert.FileExists(t, filepath.Join(meta, "1.targets.json"))
	assert.Contains(t, got.stdout, "image ghcr.io/khaymah/dhow@sha256:")
	assert.Contains(t, got.stdout, "artifact server linux/amd64")

	mismatch := writeFile(t, work, "other-release.json", strings.Replace(readFile(t, filepath.Join(out, "dhow-release.json")), "ghcr.io/khaymah/dhow", "ghcr.io/example/other", 1))
	swapped := append([]string(nil), signArgs...)
	for i, arg := range swapped {
		if arg == filepath.Join(out, "dhow-release.json") {
			swapped[i] = mismatch
		}
	}
	swapped[len(swapped)-3] = filepath.Join(work, "never")
	assert.Equal(t, 1, execute(t, "yes\n", start, swapped...).code)
	assert.NoFileExists(t, filepath.Join(work, "never", "1.targets.json"))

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
	writeFile(t, sums, "v1.0.0/dhow-release.json", readFile(t, filepath.Join(out, "dhow-release.json")))
	got = execute(t, "", start, "monitor", "-meta", meta, "-sums-dir", sums, "-images", "-root", root)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Equal(t, "v1.0.0 ghcr.io/khaymah/dhow@sha256:"+strings.Repeat("e", 64)+"\n", got.stdout)
	got = execute(t, "", start, "monitor", "-meta", meta, "-sums-dir", sums, "-root", root)
	require.Equal(t, 0, got.code, got.stderr)
	assert.Contains(t, got.stdout, "mismatch=false")
	writeFile(t, sums, "v1.0.0/SHA256SUMS", strings.Replace(readFile(t, filepath.Join(sums, "v1.0.0", "SHA256SUMS")), "a", "b", 1))
	got = execute(t, "", start, "monitor", "-meta", meta, "-sums-dir", sums, "-issue-file", issue, "-root", root)
	assert.Equal(t, 1, got.code)
	assert.Contains(t, readFile(t, issue), "does not agree")
	writeFile(t, sums, "v1.0.0/SHA256SUMS", readFile(t, filepath.Join(dist, "SHA256SUMS")))

	renewed := execute(t, "yes\n", start.Add(100*24*time.Hour), "sign-targets", "-expect-version", "1", "-renew-from", meta, "-key", filepath.Join(usb, tufrepo.TargetsKey), "-root", root, "-out", meta, "-passphrase-file", phrase)
	require.Equal(t, 0, renewed.code, renewed.stderr)
	assert.FileExists(t, filepath.Join(meta, "2.targets.json"))
}

func TestRotatingTheRootNeedsEnoughOldKeys(t *testing.T) {
	work := t.TempDir()
	usb := filepath.Join(work, "usb")
	phrases := phraseFiles(t, work)
	got := execute(t, "", start, "keys", "init", "-out", usb, "-root-dirs", sticks(work, "stick"), "-passphrase-files", phrases, "-work-factor", "15")
	require.Equal(t, 0, got.code, got.stderr)
	root := filepath.Join(usb, "1.root.json")
	rotated := filepath.Join(work, "rotated")
	keyFiles := filepath.Join(work, "stick-a", "root-1.key.age") + "," + filepath.Join(work, "stick-c", "root-3.key.age")
	oldPhrases := filepath.Join(work, "phrase1.txt") + "," + filepath.Join(work, "phrase3.txt")
	one := execute(t, "", start, "keys", "rotate-root", "-root", root, "-key-files", filepath.Join(work, "stick-a", "root-1.key.age"), "-passphrase-files", filepath.Join(work, "phrase1.txt"), "-out", rotated)
	assert.Equal(t, 1, one.code, "one root key cannot change the root")
	got = execute(t, "", start, "keys", "rotate-root", "-root", root, "-key-files", keyFiles, "-passphrase-files", oldPhrases, "-out", rotated)
	require.Equal(t, 0, got.code, got.stderr)
	assert.FileExists(t, filepath.Join(rotated, "2.root.json"))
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
	rootFile := writeFile(t, work, "root.json", string(feed.Embedded))
	got := execute(t, "", start, "build", "-root", rootFile, "-tag", "v1.0.0", "-kind", "patch", "-dist", dist, "-image-repository", "ghcr.io/khaymah/dhow",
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

func TestPassphraseAndOnlineKeyRotationCommands(t *testing.T) {
	work := t.TempDir()
	got := execute(t, "", start, "keys", "passphrase")
	require.Equal(t, 0, got.code, got.stderr)
	assert.Len(t, strings.Fields(got.stdout), 10)
	assert.Equal(t, 2, execute(t, "", start, "keys", "passphrase", "-words", "3").code)

	usb := filepath.Join(work, "usb")
	phrases := phraseFiles(t, work)
	require.Equal(t, 0, execute(t, "", start, "keys", "init", "-out", usb, "-root-dirs", sticks(work, "stick"), "-passphrase-files", phrases, "-work-factor", "15").code)
	keyFiles := filepath.Join(work, "stick-a", "root-1.key.age") + "," + filepath.Join(work, "stick-c", "root-3.key.age")
	oldPhrases := filepath.Join(work, "phrase1.txt") + "," + filepath.Join(work, "phrase3.txt")
	timestamp := filepath.Join(work, "new", "timestamp.key")
	got = execute(t, "", start, "keys", "rotate-root", "-root", filepath.Join(usb, "1.root.json"), "-key-files", keyFiles, "-passphrase-files", oldPhrases,
		"-new-timestamp-key", timestamp, "-out", filepath.Join(work, "rotated"))
	require.Equal(t, 0, got.code, got.stderr)
	assert.FileExists(t, timestamp)
	assert.FileExists(t, filepath.Join(work, "rotated", "2.root.json"))
}
