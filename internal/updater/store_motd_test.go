package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusWithCommandsWritesTheLoginNoticeAndALaterStatusRemovesIt(t *testing.T) {
	base := t.TempDir()
	requestDir, motdDir := filepath.Join(base, "request"), filepath.Join(base, "motd.d")
	for _, dir := range []string{requestDir, motdDir} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	uid := uint32(os.Geteuid())
	store := DiskStore{RequestDir: requestDir, StateDir: base, MotdPath: filepath.Join(motdDir, "50-dhow-update"), RequestUID: uid, OwnUID: uid}
	st := Status{Schema: StatusSchema, Result: ResultNeedsAttention, Commands: attentionCommands}
	if err := store.WriteStatus(st); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(store.MotdPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range attentionCommands {
		if !strings.Contains(string(got), "  "+command+"\n") {
			t.Fatalf("the notice lacks %q: %q", command, got)
		}
	}
	if info, _ := os.Stat(store.MotdPath); info.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", info.Mode())
	}
	if err := store.WriteStatus(Status{Schema: StatusSchema, Result: ResultOK, Commands: []string{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.MotdPath); !os.IsNotExist(err) {
		t.Fatalf("the notice stayed after a good status: %v", err)
	}
}

func TestAMissingNoticeDirectoryDoesNotFailTheStatus(t *testing.T) {
	base := t.TempDir()
	uid := uint32(os.Geteuid())
	store := DiskStore{RequestDir: base, StateDir: base, MotdPath: filepath.Join(base, "missing", "50-dhow-update"), RequestUID: uid, OwnUID: uid}
	if err := store.WriteStatus(Status{Schema: StatusSchema, Commands: attentionCommands}); err != nil {
		t.Fatalf("the status failed because of the notice: %v", err)
	}
}
