package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	agentv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/agent/v1"
)

func listNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	return names
}

func FuzzSecretFileNames(f *testing.F) {
	for _, s := range [][2]string{
		{"token", "key"},
		{"..", "x"},
		{".", "x"},
		{"", "x"},
		{"a/b", "x"},
		{"../escape", "x"},
		{"/etc/passwd", "x"},
		{"a", "a"},
		{"a\x00b", "x"},
		{"سر", "مفتاح"},
		{"-rf", "--"},
		{"a\\..\\b", "x"},
		{"...", "x"},
		{"a ", " a"},
	} {
		f.Add(s[0], s[1], []byte("secret value"))
	}
	f.Fuzz(func(t *testing.T, first, second string, data []byte) {
		root := t.TempDir()
		dir := filepath.Join(root, "secrets")
		files := []*agentv1.SecretFile{{Name: first, Data: data}, {Name: second, Data: data}}
		written, err := writeSecretFiles(dir, files)
		if err != nil {
			if written != nil {
				t.Fatal("writeSecretFiles returned files together with an error")
			}
			if left := listNames(t, dir); len(left) != 0 {
				t.Fatalf("a refused set left files behind: %q", left)
			}
			if outside := listNames(t, root); !slices.Equal(outside, []string{"secrets"}) {
				t.Fatalf("a refused set wrote outside the secrets directory: %q", outside)
			}
			return
		}
		want := []string{first, second}
		slices.Sort(want)
		if got := listNames(t, dir); !slices.Equal(got, want) {
			t.Fatalf("the secrets directory holds %q, want %q", got, want)
		}
		if outside := listNames(t, root); !slices.Equal(outside, []string{"secrets"}) {
			t.Fatalf("a secret was written outside the secrets directory: %q", outside)
		}
		for _, name := range want {
			info, err := os.Lstat(filepath.Join(dir, name))
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o400 {
				t.Fatalf("a secret file %q is not a regular read-only file: %v %v", name, info, err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || !bytes.Equal(raw, data) {
				t.Fatalf("a secret file %q changed: %v", name, err)
			}
		}
		wipeSecretFiles(dir, written)
		if left := listNames(t, dir); len(left) != 0 {
			t.Fatalf("a wipe left files behind: %q", left)
		}
	})
}
