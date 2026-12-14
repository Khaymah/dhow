package podman

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	sandbox "github.com/Khaymah/dhow/apps/runner/internal/Sandbox"
)

func writeCgroup(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	root := t.TempDir()
	rel := "/system.slice/dhow-runner.service/libpod-payload-abc"
	dir := filepath.Join(root, rel)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, rel
}

func TestVerifyCgroup(t *testing.T) {
	spec := sandbox.PrepareSpec{
		Resources: sandbox.Resources{CPUMillis: 500, MemoryBytes: 128 << 20, Pids: 64, DiskBytes: 16 << 20},
		DiskMode:  config.DiskModeTmpfs,
	}
	enforced := map[string]string{
		"memory.max": "150994944", "memory.swap.max": "0", "pids.max": "64", "cpu.max": "50000 100000",
	}
	with := func(k, v string) map[string]string {
		out := map[string]string{}
		for a, b := range enforced {
			out[a] = b
		}
		if v == "" {
			delete(out, k)
		} else {
			out[k] = v
		}
		return out
	}
	tests := []struct {
		name  string
		files map[string]string
		path  string
		ok    bool
	}{
		{"every limit is in force", enforced, "", true},
		{"no memory limit", with("memory.max", "max"), "", false},
		{"swap allowed", with("memory.swap.max", "max"), "", false},
		{"no pids limit", with("pids.max", "max"), "", false},
		{"no CPU limit", with("cpu.max", "max 100000"), "", false},
		{"a different CPU limit", with("cpu.max", "100000 100000"), "", false},
		{"the controller is missing", with("pids.max", ""), "", false},
		{"no cgroup path", enforced, "none", false},
		{"the root cgroup", enforced, "/", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, rel := writeCgroup(t, tt.files)
			switch tt.path {
			case "none":
				rel = ""
			case "/":
				rel = "/"
			}
			err := verifyCgroup(root, rel, spec)
			if tt.ok && err != nil {
				t.Fatalf("want the limits accepted, got %v", err)
			}
			if !tt.ok && !errors.Is(err, ErrPolicyMismatch) {
				t.Fatalf("want ErrPolicyMismatch, got %v", err)
			}
		})
	}
}

func TestVerifyCgroupIOMax(t *testing.T) {
	spec := sandbox.PrepareSpec{
		Resources: sandbox.Resources{CPUMillis: 500, MemoryBytes: 128 << 20, Pids: 64, DiskBytes: 16 << 20},
		DiskMode:  config.DiskModeTmpfs,
		IO:        sandbox.IOLimit{Device: "/dev/sda", MajMin: "8:0", Bps: 1000, Iops: 50},
	}
	base := map[string]string{"memory.max": "150994944", "memory.swap.max": "0", "pids.max": "64", "cpu.max": "50000 100000"}
	tests := []struct {
		name  string
		io    string
		noIO  bool
		limit sandbox.IOLimit
		ok    bool
	}{
		{"every I/O limit is in force", "8:0 rbps=1000 wbps=1000 riops=50 wiops=50", false, spec.IO, true},
		{"another device is listed first", "7:0 rbps=max wbps=max riops=max wiops=max\n8:0 rbps=1000 wbps=1000 riops=50 wiops=50", false, spec.IO, true},
		{"no read bytes limit", "8:0 rbps=max wbps=1000 riops=50 wiops=50", false, spec.IO, false},
		{"no write bytes limit", "8:0 rbps=1000 wbps=max riops=50 wiops=50", false, spec.IO, false},
		{"no read operations limit", "8:0 rbps=1000 wbps=1000 riops=max wiops=50", false, spec.IO, false},
		{"no write operations limit", "8:0 rbps=1000 wbps=1000 riops=50 wiops=max", false, spec.IO, false},
		{"a different limit", "8:0 rbps=2000 wbps=1000 riops=50 wiops=50", false, spec.IO, false},
		{"the device has no line", "7:0 rbps=1000 wbps=1000 riops=50 wiops=50", false, spec.IO, false},
		{"io.max is empty", "", false, spec.IO, false},
		{"the controller is missing", "", true, spec.IO, false},
		{"no I/O limit was asked for", "", true, sandbox.IOLimit{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{}
			for k, v := range base {
				files[k] = v
			}
			if !tt.noIO {
				files["io.max"] = tt.io
			}
			root, rel := writeCgroup(t, files)
			s := spec
			s.IO = tt.limit
			err := verifyCgroup(root, rel, s)
			if tt.ok && err != nil {
				t.Fatalf("want the limits accepted, got %v", err)
			}
			if !tt.ok && !errors.Is(err, ErrPolicyMismatch) {
				t.Fatalf("want ErrPolicyMismatch, got %v", err)
			}
		})
	}
}

func TestOomKillsReadsTheCounter(t *testing.T) {
	root, rel := writeCgroup(t, map[string]string{"memory.events": "low 0\nhigh 0\nmax 4\noom 2\noom_kill 2\noom_group_kill 0"})
	if got := oomKills(filepath.Join(root, rel)); got != 2 {
		t.Fatalf("want 2 OOM kills, got %d", got)
	}
	if got := oomKills(""); got != 0 {
		t.Fatalf("no cgroup means no OOM kills, got %d", got)
	}
}

func TestKillCgroupWritesCgroupKillOnlyWhenPodmanKillLeftProcesses(t *testing.T) {
	ctx := context.Background()
	empty := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(empty, "cgroup.events"), []byte("populated 0\nfrozen 0\n"), 0o600))
	require.NoError(t, killCgroup(ctx, empty, 50*time.Millisecond))
	_, err := os.Stat(filepath.Join(empty, "cgroup.kill"))
	assert.ErrorIs(t, err, os.ErrNotExist, "an empty cgroup is not killed again")

	require.NoError(t, killCgroup(ctx, filepath.Join(t.TempDir(), "gone"), 50*time.Millisecond), "a removed cgroup is done")
	require.NoError(t, killCgroup(ctx, "", 50*time.Millisecond), "a sandbox that never started has no cgroup")

	stuck := t.TempDir()
	events := filepath.Join(stuck, "cgroup.events")
	require.NoError(t, os.WriteFile(events, []byte("populated 1\nfrozen 0\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(stuck, "cgroup.kill"), nil, 0o600))
	err = killCgroup(ctx, stuck, 50*time.Millisecond)
	assert.ErrorIs(t, err, sandbox.ErrSurvivors)
	written, readErr := os.ReadFile(filepath.Join(stuck, "cgroup.kill"))
	require.NoError(t, readErr)
	assert.Equal(t, "1", string(written))

	unknown := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(unknown, "cgroup.events"), []byte("frozen 0\n"), 0o600))
	_, err = populated(unknown)
	require.Error(t, err, "cgroup.events without a populated line is not read as empty")
	assert.ErrorIs(t, killCgroup(ctx, unknown, 50*time.Millisecond), sandbox.ErrSurvivors)

	freed := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(freed, "cgroup.events"), []byte("populated 1\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(freed, "cgroup.kill"), nil, 0o600))
	go func() {
		for {
			if got, err := os.ReadFile(filepath.Join(freed, "cgroup.kill")); err == nil && string(got) == "1" {
				_ = os.WriteFile(filepath.Join(freed, "cgroup.events"), []byte("populated 0\n"), 0o600)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	assert.NoError(t, killCgroup(ctx, freed, time.Second), "cgroup.kill emptied the cgroup")
}
