package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

type recordedRunner struct {
	commands  []Command
	inherited [][]string
	output    string
	err       error
}

func (r *recordedRunner) Run(_ context.Context, c Command) ([]byte, error) {
	r.commands = append(r.commands, c)
	var seen []string
	for _, f := range c.Inherit {
		body, err := io.ReadAll(io.NewSectionReader(f, 0, 1<<16))
		if err != nil {
			return nil, err
		}
		seen = append(seen, string(body))
	}
	r.inherited = append(r.inherited, seen)
	return []byte(r.output), r.err
}

type memorySource map[string][]byte

func (m memorySource) Fetch(_ context.Context, name string, limit int64, _ string) (updatefeed.Document, error) {
	body, ok := m[name]
	if !ok {
		return updatefeed.Document{}, updatefeed.ErrNotFound
	}
	if int64(len(body)) > limit {
		return updatefeed.Document{}, updatefeed.ErrTooLarge
	}
	return updatefeed.Document{Body: body}, nil
}

type fakeFeed struct {
	targets map[string]updatefeed.Target
	state   updatefeed.State
	seen    updatefeed.State
	release updatefeed.Release
}

func (f *fakeFeed) Refresh(_ context.Context, state updatefeed.State) (updatefeed.Result, error) {
	f.seen = state
	return updatefeed.Result{State: f.state, Targets: f.targets}, nil
}

func (f *fakeFeed) Release(context.Context, string, map[string]updatefeed.Target) (updatefeed.Release, error) {
	return f.release, nil
}

func TestFeedSourceRefusesVersionsTheSignedTargetsDoNotList(t *testing.T) {
	store := diskStore(t)
	if err := store.WriteFeed(updatefeed.State{RootVersion: 2, ETag: "stale"}); err != nil {
		t.Fatal(err)
	}
	feed := &fakeFeed{
		targets: map[string]updatefeed.Target{releasePath("1.1.0"): {Length: 1, Sha256: "00"}},
		state:   updatefeed.State{RootVersion: 2, TargetsVersion: 9}, release: updatefeed.Release{Version: "1.1.0"},
	}
	source := FeedSource{Client: feed, Store: store}
	if _, err := source.Release(t.Context(), "1.2.0"); !errors.Is(err, ErrNotInFeed) {
		t.Fatalf("got %v", err)
	}
	if feed.seen.ETag != "" || feed.seen.RootVersion != 2 {
		t.Fatalf("the stored state must be used, without its ETag, so every file is fetched: %+v", feed.seen)
	}
	if stored, _, err := store.ReadFeed(); err != nil || stored.TargetsVersion != 9 {
		t.Fatalf("the verified state must be stored even when the version is missing: %+v %v", stored, err)
	}
	if rel, err := source.Release(t.Context(), "1.1.0"); err != nil || rel.Version != "1.1.0" {
		t.Fatalf("got %+v %v", rel, err)
	}
}

func TestFeedSourceChecksTheArchiveAgainstTheSignedLengthAndHash(t *testing.T) {
	data := buildArchive(t, newBinary)
	art := updatefeed.Artifact{Name: "dhow-server_1.1.0_linux_amd64.tar.gz", Sha256: hashBytes(data), Size: int64(len(data))}
	rel := updatefeed.Release{Version: "1.1.0"}
	good := FeedSource{Targets: memorySource{"v1.1.0/" + art.Name: data}}
	if got, err := good.Archive(t.Context(), rel, art); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("got %v", err)
	}
	flipped := bytes.Clone(data)
	flipped[len(flipped)/2] ^= 1
	bad := FeedSource{Targets: memorySource{"v1.1.0/" + art.Name: flipped}}
	if _, err := bad.Archive(t.Context(), rel, art); !errors.Is(err, updatefeed.ErrSignatureInvalid) {
		t.Fatalf("a changed archive: %v", err)
	}
	longer := FeedSource{Targets: memorySource{"v1.1.0/" + art.Name: append(bytes.Clone(data), 0)}}
	if _, err := longer.Archive(t.Context(), rel, art); err == nil {
		t.Fatal("an archive longer than the signed size was accepted")
	}
}

func tarWith(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range headers {
		body := []byte(h.PAXRecords["body"])
		h.PAXRecords = nil
		h.Size = int64(len(body))
		if h.Typeflag == tar.TypeSymlink {
			h.Size = 0
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil && h.Typeflag != tar.TypeSymlink {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractBinary(t *testing.T) {
	file := func(name, body string) tar.Header {
		return tar.Header{Name: name, Mode: 0o755, Typeflag: tar.TypeReg, PAXRecords: map[string]string{"body": body}}
	}
	if got, err := extractBinary(buildArchive(t, newBinary)); err != nil || !bytes.Equal(got, newBinary) {
		t.Fatalf("a normal archive: %v", err)
	}
	cases := map[string][]byte{
		"not an executable":     tarWith(t, file("dhow-server", "#!/bin/sh\necho hi")),
		"no server binary":      tarWith(t, file("LICENSE", "\x7fELF")),
		"a path outside":        tarWith(t, file("../dhow-server", "\x7fELF")),
		"an absolute path":      tarWith(t, file("/usr/bin/dhow-server", "\x7fELF")),
		"a link as the binary":  tarWith(t, tar.Header{Name: "dhow-server", Linkname: "/bin/sh", Typeflag: tar.TypeSymlink, Mode: 0o777}),
		"the binary twice":      tarWith(t, file("dhow-server", "\x7fELF"), file("dhow-server", "\x7fELF2")),
		"not a gzip stream":     []byte("plain text"),
		"too many entries":      tarWith(t, manyFiles(file, archiveMaxItems+4)...),
		"an empty archive":      tarWith(t),
		"a directory as binary": tarWith(t, tar.Header{Name: "dhow-server/", Typeflag: tar.TypeDir, Mode: 0o755}),
	}
	for name, data := range cases {
		if _, err := extractBinary(data); CodeOf(err) != CodeArtifactBad {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func manyFiles(file func(name, body string) tar.Header, n int) []tar.Header {
	out := make([]tar.Header, 0, n)
	for i := range n {
		out = append(out, file("f"+strings.Repeat("x", i+1), "x"))
	}
	return out
}

func TestSelectArtifactNeedsExactlyOneServerArchiveForThisMachine(t *testing.T) {
	server := func(arch, name string) updatefeed.Artifact {
		return updatefeed.Artifact{Component: ServerComponent, Os: "linux", Arch: arch, Name: name, Sha256: strings.Repeat("a", 64), Size: 10}
	}
	cases := map[string]struct {
		artifacts []updatefeed.Artifact
		ok        bool
	}{
		"one match":                {[]updatefeed.Artifact{server("amd64", "a.tar.gz"), server("arm64", "b.tar.gz")}, true},
		"none for this arch":       {[]updatefeed.Artifact{server("arm64", "b.tar.gz")}, false},
		"two for this arch":        {[]updatefeed.Artifact{server("amd64", "a.tar.gz"), server("amd64", "c.tar.gz")}, false},
		"not an archive":           {[]updatefeed.Artifact{server("amd64", "a.bin")}, false},
		"another component":        {[]updatefeed.Artifact{{Component: "runner", Os: "linux", Arch: "amd64", Name: "r.tar.gz", Size: 1}}, false},
		"larger than the limit":    {[]updatefeed.Artifact{{Component: ServerComponent, Os: "linux", Arch: "amd64", Name: "a.tar.gz", Size: MaxBinaryBytes + 1}}, false},
		"a windows binary is not":  {[]updatefeed.Artifact{{Component: ServerComponent, Os: "windows", Arch: "amd64", Name: "a.tar.gz", Size: 1}}, false},
		"architecture independent": {[]updatefeed.Artifact{server("any", "a.tar.gz")}, true},
	}
	for name, tc := range cases {
		_, err := selectArtifact(updatefeed.Release{Artifacts: tc.artifacts}, "amd64")
		if (err == nil) != tc.ok {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestDiskFilesStageInstallSaveAndPrune(t *testing.T) {
	root := t.TempDir()
	files := DiskFiles{StageDir: filepath.Join(root, "stage"), PreviousDir: filepath.Join(root, "previous"), DryRunDir: filepath.Join(root, "dryrun")}
	for _, bad := range []string{"", "../x", "a/b", ".hidden"} {
		if _, err := files.Stage(bad, []byte("x")); err == nil {
			t.Errorf("the stage name %q was accepted", bad)
		}
	}
	staged, err := files.Stage(ServerBinaryName, newBinary)
	if err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(root, "bin", "dhow-server")
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installed, oldBinary, 0o755); err != nil {
		t.Fatal(err)
	}
	saved, err := files.SavePrevious(installed, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := files.SavePrevious(installed, "../1.0.0"); err == nil {
		t.Fatal("a version that is a path was accepted")
	}
	if err := files.Install(staged, installed); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(installed); !bytes.Equal(got, newBinary) {
		t.Fatal("the new binary is not installed")
	}
	if info, _ := os.Stat(installed); info.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v", info.Mode())
	}
	if want, err := files.Hash(saved); err != nil || want != hashBytes(oldBinary) {
		t.Fatalf("the saved copy is not the old binary: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(installed)); len(entries) != 1 {
		t.Fatalf("temporary files were left next to the binary: %d entries", len(entries))
	}
	if free, err := files.FreeBytes(); err != nil || free == 0 {
		t.Fatalf("free %d %v", free, err)
	}
	old := time.Now().Add(-10 * 24 * time.Hour)
	other := filepath.Join(files.PreviousDir, PreviousPrefix+"0.9.0")
	if err := os.WriteFile(other, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{other, saved} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := files.PrunePrevious(time.Now().Add(-7*24*time.Hour), saved); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an old binary was kept")
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatal("the binary named to keep was removed")
	}
	if err := files.ClearStage(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(staged); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the stage was not cleared")
	}
}

func TestFileLockerAllowsOneHolder(t *testing.T) {
	locker := FileLocker{Path: filepath.Join(t.TempDir(), "run", "lock")}
	unlock, err := locker.Lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := locker.Lock(t.Context()); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second holder got %v", err)
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	again, err := locker.Lock(t.Context())
	if err != nil {
		t.Fatalf("the lock was not released: %v", err)
	}
	if err := again(); err != nil {
		t.Fatal(err)
	}
}

func TestCommandToolsBuildArgvAndCheckTheBackupPath(t *testing.T) {
	dir := "/var/lib/dhow-update/backups/pre-update"
	runner := &recordedRunner{output: "Backup written: " + dir + "/dhow-backup-1.0.0-20261103T030000Z.dhowbak\nSize: 1 bytes\n"}
	tools := CommandTools{Runner: runner, KeyFile: "/etc/dhow/backup.key", DatabaseName: "dhow", BackupDir: dir, DumpCommand: "pg_dump", ServiceUser: "dhow"}
	path, err := tools.BackupCreate(t.Context(), installedPath, 3)
	if err != nil || !strings.HasPrefix(path, dir) {
		t.Fatalf("got %q %v", path, err)
	}
	got := runner.commands[0]
	if got.Name != installedPath || strings.Join(got.Args, " ") != "backup create --out "+dir+" --key-file /etc/dhow/backup.key" || got.Env[0] != "DHOW_BACKUP_KEEP=3" {
		t.Fatalf("command %+v", got)
	}
	for name, output := range map[string]string{
		"a path in another directory": "Backup written: /tmp/dhow-backup-1.0.0-20261103T030000Z.dhowbak\n",
		"a name that is not a backup": "Backup written: " + dir + "/passwd\n",
		"a path that climbs":          "Backup written: " + dir + "/../x/dhow-backup-1.0.0-20261103T030000Z.dhowbak\n",
		"no line":                     "nothing\n",
	} {
		runner.output = output
		if _, err := tools.BackupCreate(t.Context(), installedPath, 3); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := tools.BackupRestore(t.Context(), "/previous/dhow-server-1.0.0", "/b/file.dhowbak"); err != nil {
		t.Fatal(err)
	}
	restore := runner.commands[len(runner.commands)-1]
	if restore.User != "" || !strings.Contains(strings.Join(restore.Args, " "), "--confirm replace-dhow") || restore.Args[2] != "/b/file.dhowbak" {
		t.Fatalf("restore %+v", restore)
	}
	runner.output = "pg_dump (PostgreSQL) 18.1 (Debian 18.1-1)\n"
	if major, err := tools.DumpMajor(t.Context()); err != nil || major != 18 {
		t.Fatalf("major %d %v", major, err)
	}
	runner.output = "nothing here"
	if _, err := tools.DumpMajor(t.Context()); err == nil {
		t.Fatal("an unreadable version was accepted")
	}
}

func TestSystemdUsesArgvWithADoubleDashAndReadsTheShowFields(t *testing.T) {
	runner := &recordedRunner{output: "MainPID=4242\nNRestarts=2\n"}
	s := Systemd{Runner: runner}
	if err := errors.Join(s.Stop(t.Context()), s.Restart(t.Context())); err != nil {
		t.Fatal(err)
	}
	for _, c := range runner.commands {
		if c.Name != "systemctl" || c.Args[len(c.Args)-2] != "--" || c.Args[len(c.Args)-1] != DefaultUnit {
			t.Fatalf("command %+v", c)
		}
	}
	if n, err := s.Restarts(t.Context()); err != nil || n != 2 {
		t.Fatalf("restarts %d %v", n, err)
	}
	runner.output = "MainPID=0\nNRestarts=0\n"
	if _, err := s.RunningSha256(t.Context()); err == nil {
		t.Fatal("a stopped service has no running binary")
	}
	runner.output = "garbage"
	if _, err := s.Restarts(t.Context()); err == nil {
		t.Fatal("unreadable systemd output was accepted")
	}
}

func TestExecRunnerNeverInterpretsArguments(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	out, err := ExecRunner{}.Run(t.Context(), Command{Name: "echo", Args: []string{"a; touch " + marker, "$(touch " + marker + ")"}})
	if err != nil || !strings.Contains(string(out), "; touch") {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an argument was run by a shell")
	}
	if _, err := (ExecRunner{}).Run(t.Context(), Command{Name: "false"}); err == nil {
		t.Fatal("a failing command returned no error")
	}
	big, err := ExecRunner{}.Run(t.Context(), Command{Name: "head", Args: []string{"-c", "200000", "/dev/zero"}})
	if err != nil || len(big) != maxOutputBytes {
		t.Fatalf("output %d bytes, %v", len(big), err)
	}
	env, err := ExecRunner{}.Run(t.Context(), Command{Name: "env", Env: []string{"DHOW_UPDATER_TEST=1"}})
	if err != nil || !strings.Contains(string(env), "DHOW_UPDATER_TEST=1") {
		t.Fatalf("env %v", err)
	}
	home, err := ExecRunner{}.Run(t.Context(), Command{Name: "env", Env: []string{"HOME=/elsewhere"}})
	if err != nil || !strings.Contains(string(home), "HOME=/elsewhere\n") || strings.Count(string(home), "\nHOME=") > 1 {
		t.Fatalf("a later HOME must replace the inherited one: %v", err)
	}
	wd, err := ExecRunner{}.Run(t.Context(), Command{Name: "pwd", Dir: dir})
	if err != nil || strings.TrimSpace(string(wd)) != dir {
		t.Fatalf("the command ran in %q, want %s: %v", wd, dir, err)
	}
}

func TestDryRunHandsTheSecretsOverAsDescriptorsAndLeavesNothingOnDisk(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keyFile, adminFile := filepath.Join(dir, "key"), filepath.Join(dir, "admin")
	if err := errors.Join(os.WriteFile(keyFile, []byte("key bytes\n"), 0o600), os.WriteFile(adminFile, []byte("postgres://admin\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	secrets := t.TempDir()
	runner := &recordedRunner{}
	tools := CommandTools{
		Runner: runner, KeyFile: keyFile, AdminURLFile: adminFile, DatabaseURL: "postgres://dhow@db/dhow", ServiceUser: me.Username, SecretDir: secrets,
	}
	if err := tools.DryRun(t.Context(), stagePath, "/b/file.dhowbak", "/dryrun"); err != nil {
		t.Fatal(err)
	}
	dry := runner.commands[0]
	if dry.User != me.Username || dry.Name != stagePath || dry.Dir != "/dryrun" ||
		strings.Join(dry.Args, " ") != "migrate dry-run --against-backup /b/file.dhowbak --key-file /dev/fd/3 --work-dir /dryrun --admin-url-file /dev/fd/5" ||
		!slices.Equal(dry.Env, []string{"DHOW_DATABASE_URL_FILE=/dev/fd/4", "CREDENTIALS_DIRECTORY=", "HOME=/dryrun"}) {
		t.Fatalf("dry run %+v", dry)
	}
	if !slices.Equal(runner.inherited[0], []string{"key bytes\n", "postgres://dhow@db/dhow\n", "postgres://admin\n"}) {
		t.Fatalf("descriptors %q", runner.inherited[0])
	}
	if entries, err := os.ReadDir(secrets); err != nil || len(entries) != 0 {
		t.Fatalf("a secret stayed in the state folder: %d entries %v", len(entries), err)
	}
	for _, f := range dry.Inherit {
		if _, err := f.Stat(); err == nil {
			t.Fatal("a secret descriptor stayed open")
		}
	}
}
