package updater

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestARollbackRequestFromTheFileIsRefusedAndPinsNothing(t *testing.T) {
	w := newWorld(t)
	s := diskStore(t)
	writeRequestFile(t, s, strings.Replace(validRequest, `"policy"`, `"rollback"`, 1), 0o600)
	if err := w.engine(t, s).Apply(t.Context()); CodeOf(err) != CodeRequestInvalid {
		t.Fatalf("got %v", err)
	}
	assertUntouched(t, w)
	if failed, err := s.ReadFailed(); err != nil || len(failed) != 0 {
		t.Fatalf("failed %v %v", failed, err)
	}
	if _, err := os.Lstat(s.RequestPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the refused request is still there")
	}
}

func TestVerifyFailsClosedOnUnsafeDirectories(t *testing.T) {
	cases := map[string]func(t *testing.T, s *DiskStore){
		"a state directory that is a link": func(t *testing.T, s *DiskStore) {
			real := filepath.Join(filepath.Dir(s.StateDir), "real-state")
			if err := os.Rename(s.StateDir, real); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, s.StateDir); err != nil {
				t.Fatal(err)
			}
		},
		"a state directory that belongs to another user": func(t *testing.T, s *DiskStore) { s.OwnUID++ },
		"a state directory that group can enter": func(t *testing.T, s *DiskStore) {
			if err := os.Chmod(s.StateDir, 0o750); err != nil {
				t.Fatal(err)
			}
		},
		"a state directory below a directory that others can write": func(t *testing.T, s *DiskStore) {
			inner := filepath.Join(filepath.Dir(s.StateDir), "inner")
			if err := os.Mkdir(inner, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(s.StateDir, filepath.Join(inner, "state")); err != nil {
				t.Fatal(err)
			}
			s.StateDir = filepath.Join(inner, "state")
			if err := os.Chmod(inner, 0o777); err != nil {
				t.Fatal(err)
			}
		},
		"a request directory that is a link": func(t *testing.T, s *DiskStore) {
			real := filepath.Join(filepath.Dir(s.RequestDir), "elsewhere")
			if err := os.Mkdir(real, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(s.RequestDir); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, s.RequestDir); err != nil {
				t.Fatal(err)
			}
		},
		"a request directory that others can write": func(t *testing.T, s *DiskStore) {
			if err := os.Chmod(s.RequestDir, 0o777); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			s := diskStore(t)
			if err := s.Verify(); err != nil {
				t.Fatalf("the good layout was refused: %v", err)
			}
			setup(t, &s)
			if err := s.Verify(); err == nil {
				t.Fatal("an unsafe layout was accepted")
			}
			w := newWorld(t)
			if err := w.engine(t, s).Apply(t.Context()); CodeOf(err) != CodeUnsafeDirectory {
				t.Fatalf("the engine got %v", err)
			}
			assertUntouched(t, w)
		})
	}
}

func TestVerifyCreatesAMissingStateDirectoryPrivately(t *testing.T) {
	s := diskStore(t)
	if err := os.Remove(s.StateDir); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.StateDir)
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("%v %v", info, err)
	}
}

func TestStatusIsNeverWrittenThroughALinkedRequestDirectory(t *testing.T) {
	s := diskStore(t)
	elsewhere := filepath.Join(filepath.Dir(s.RequestDir), "elsewhere")
	if err := os.Mkdir(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(s.RequestDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, s.RequestDir); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteStatus(Status{Schema: StatusSchema}); !errors.Is(err, ErrUnsafeDir) {
		t.Fatalf("got %v", err)
	}
	if err := s.ConsumeRequest(""); !errors.Is(err, ErrUnsafeDir) {
		t.Fatalf("consume got %v", err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatalf("%d files were written through the link", len(entries))
	}
}

func TestADirectoryNamedRequestDoesNotBlockTheNextRequest(t *testing.T) {
	w := newWorld(t)
	s := diskStore(t)
	if err := os.MkdirAll(filepath.Join(s.RequestPath(), "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.engine(t, s).Apply(t.Context()); CodeOf(err) != CodeRequestInvalid {
		t.Fatalf("got %v", err)
	}
	if info, err := os.Lstat(s.RequestPath()); err == nil {
		t.Fatalf("the directory still blocks the request name: %v", info.Mode())
	}
	if _, err := os.Stat(filepath.Join(s.RequestDir, rejectedName, "inner")); err != nil {
		t.Fatalf("the directory was not set aside: %v", err)
	}
	writeRequestFile(t, s, validRequest, 0o600)
	w.now = time.Date(2026, 11, 3, 3, 30, 0, 0, time.UTC)
	if err := w.engine(t, s).Apply(t.Context()); err != nil {
		t.Fatalf("the next request failed: %v", err)
	}
	if !bytes.Equal(w.installed, newBinary) {
		t.Fatal("the next request was not applied")
	}
}

func TestConsumeRequestLeavesANewerRequest(t *testing.T) {
	const newer = "0193b0c2-6a1e-7c3e-9a51-3f0f6c1d2b7b"
	s := diskStore(t)
	writeRequestFile(t, s, strings.Replace(validRequest, testRequestID, newer, 1), 0o600)
	if err := s.ConsumeRequest(testRequestID); err != nil {
		t.Fatal(err)
	}
	if req, found, err := s.ReadRequest(); err != nil || !found || req.RequestId != newer {
		t.Fatalf("the newer request is gone: %+v %v %v", req, found, err)
	}
	if err := s.ConsumeRequest(newer); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := s.ReadRequest(); found {
		t.Fatal("the request with the same id is still there")
	}
	writeRequestFile(t, s, "not json", 0o600)
	if err := s.ConsumeRequest(testRequestID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(s.RequestPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a request that cannot be read must be removed")
	}
}

const leakCanary = "canary" + "value"

type pgFailTools struct {
	*world
	real CommandTools
}

func (p pgFailTools) Database(ctx context.Context) (DatabaseInfo, error) {
	return p.real.Database(ctx)
}

func TestAConnectionErrorNeverReachesTheStatusFile(t *testing.T) {
	w := newWorld(t)
	address := url.URL{Scheme: "postgres", User: url.UserPassword("dhowuser", leakCanary), Host: "127.0.0.1:1", Path: "/dhowdb", RawQuery: "sslmode=disable&connect_timeout=1"}
	w.tools = pgFailTools{world: w, real: CommandTools{DatabaseURL: address.String()}}
	s := diskStore(t)
	writeRequestFile(t, s, validRequest, 0o600)
	w.now = time.Date(2026, 11, 3, 3, 30, 0, 0, time.UTC)
	err := w.engine(t, s).Apply(t.Context())
	if CodeOf(err) != CodePreflightPostgres {
		t.Fatalf("got %v", err)
	}
	raw, rerr := os.ReadFile(s.StatusPath())
	if rerr != nil {
		t.Fatal(rerr)
	}
	for _, leak := range []string{"dhowuser", leakCanary, "127.0.0.1", "dhowdb"} {
		if bytes.Contains(raw, []byte(leak)) {
			t.Fatalf("the status file leaks %q: %s", leak, raw)
		}
	}
	if !bytes.Contains(raw, []byte(CodePreflightPostgres)) {
		t.Fatalf("the status file has no code: %s", raw)
	}
}

func TestDiskFilesVerifyChecksTheBinaryDirectory(t *testing.T) {
	base := t.TempDir()
	uid := uint32(os.Geteuid())
	bin := filepath.Join(base, "bin")
	state := filepath.Join(base, "state")
	for _, dir := range []string{bin, state} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(state, 0o700); err != nil {
		t.Fatal(err)
	}
	files := DiskFiles{StateDir: state, BinaryPath: filepath.Join(bin, "dhow-server"), OwnUID: uid, TrustFrom: base}
	if err := files.Verify(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(bin, 0o775); err != nil {
		t.Fatal(err)
	}
	if err := files.Verify(); !errors.Is(err, ErrUnsafeDir) {
		t.Fatalf("a binary directory that group can write was accepted: %v", err)
	}
}

func TestPrepareDryRunBuildsAnOwnedDirectoryAndReplacesALink(t *testing.T) {
	base := t.TempDir()
	uid, gid := os.Geteuid(), os.Getegid()
	src := filepath.Join(base, "src")
	if err := os.Mkdir(src, 0o700); err != nil {
		t.Fatal(err)
	}
	binary, backup := filepath.Join(src, "dhow-server"), filepath.Join(src, "dhow-backup-1.0.0-20261103T030000Z.dhowbak")
	if err := errors.Join(os.WriteFile(binary, newBinary, 0o755), os.WriteFile(backup, []byte("backup bytes"), 0o600)); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(base, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "dryrun")
	if err := os.Symlink(elsewhere, dir); err != nil {
		t.Fatal(err)
	}
	keyFile, adminFile := filepath.Join(src, "key"), filepath.Join(src, "admin")
	if err := errors.Join(os.WriteFile(keyFile, []byte("key bytes\n"), 0o600), os.WriteFile(adminFile, []byte("postgres://admin\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	files := DiskFiles{
		DryRunDir: dir, OwnUID: uint32(uid), DryRunUID: uint32(uid), DryRunGID: uint32(gid), TrustFrom: base,
		KeyFile: keyFile, AdminURLFile: adminFile, DatabaseURL: "postgres://dhow@db/dhow",
	}
	work, gotBinary, gotBackup, err := files.PrepareDryRun(binary, backup)
	if err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatal("the dry run wrote through the old link")
	}
	info, err := os.Lstat(work)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("directory %v %v", info, err)
	}
	for path, want := range map[string]os.FileMode{gotBinary: 0o700, gotBackup: 0o600} {
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != want || info.Sys().(*syscall.Stat_t).Uid != uint32(uid) {
			t.Fatalf("%s: %v %v", path, info, err)
		}
	}
	if got, _ := os.ReadFile(gotBackup); string(got) != "backup bytes" {
		t.Fatal("the backup was not copied")
	}
	for name, want := range map[string]string{DryRunKeyName: "key bytes\n", DryRunAdminName: "postgres://admin\n", DryRunURLName: "postgres://dhow@db/dhow\n"} {
		path := filepath.Join(work, name)
		info, err := os.Lstat(path)
		got, _ := os.ReadFile(path)
		if err != nil || info.Mode().Perm() != 0o600 || info.Sys().(*syscall.Stat_t).Uid != uint32(uid) || string(got) != want {
			t.Fatalf("%s: %v %v %q", name, info, err, got)
		}
	}
	if err := files.ClearStage(); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("the dry run directory keeps %d entries (%v), so a key copy would stay on disk", len(entries), err)
	}
}

func TestKeepBackupSurvivesPruningOfTheRotation(t *testing.T) {
	base := t.TempDir()
	files := DiskFiles{PreviousDir: filepath.Join(base, "previous")}
	backup := filepath.Join(base, "dhow-backup-1.0.0-20261103T030000Z.dhowbak")
	if err := os.WriteFile(backup, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	kept, err := files.KeepBackup(backup)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := files.KeepBackup(backup); err != nil || again != kept {
		t.Fatalf("keeping twice: %q %v", again, err)
	}
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(kept); err != nil || string(got) != "data" {
		t.Fatalf("the kept backup is gone: %v", err)
	}
	old := time.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(kept, old, old); err != nil {
		t.Fatal(err)
	}
	if err := files.PrunePrevious(time.Now().Add(-7*24*time.Hour), kept); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatal("a kept backup named to keep was pruned")
	}
	if err := files.PrunePrevious(time.Now().Add(-7 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kept); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an old kept backup was never pruned")
	}
}
