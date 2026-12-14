package podman

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	sandbox "github.com/Khaymah/dhow/apps/runner/internal/Sandbox"
)

type fakeSys struct {
	sys string
	dev string
}

func newFakeSys(t *testing.T) fakeSys {
	t.Helper()
	root := t.TempDir()
	f := fakeSys{sys: filepath.Join(root, "sys-dev-block"), dev: filepath.Join(root, "dev-block")}
	require.NoError(t, os.MkdirAll(f.sys, 0o755))
	require.NoError(t, os.MkdirAll(f.dev, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "devices", "sda", "sda1"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "devices", "dm-0"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "devices", "sda", "dev"), []byte("8:0\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "devices", "sda", "sda1", "partition"), []byte("1\n"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(root, "devices", "sda"), filepath.Join(f.sys, "8:0")))
	require.NoError(t, os.Symlink(filepath.Join(root, "devices", "sda", "sda1"), filepath.Join(f.sys, "8:1")))
	require.NoError(t, os.Symlink(filepath.Join(root, "devices", "dm-0"), filepath.Join(f.sys, "253:0")))
	for name, target := range map[string]string{"8:0": "sda", "253:0": "dm-0"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, target+".node"), nil, 0o644))
		require.NoError(t, os.Symlink(filepath.Join(root, target+".node"), filepath.Join(f.dev, name)))
	}
	return f
}

func TestIOLimitFollowsAPartitionToItsWholeDisk(t *testing.T) {
	f := newFakeSys(t)
	cfg := config.IO{Bps: 1 << 20, Iops: 500}
	tests := []struct {
		name   string
		rdev   uint64
		majMin string
		node   string
		err    bool
	}{
		{"a whole disk", unix.Mkdev(8, 0), "8:0", "sda.node", false},
		{"a partition", unix.Mkdev(8, 1), "8:0", "sda.node", false},
		{"a device mapper volume", unix.Mkdev(253, 0), "253:0", "dm-0.node", false},
		{"an anonymous device such as btrfs", unix.Mkdev(0, 42), "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ioLimitFor(f.sys, f.dev, tt.rdev, cfg)
			if tt.err {
				require.ErrorIs(t, err, ErrIODevice)
				assert.Contains(t, err.Error(), config.EnvIODevice)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.majMin, got.MajMin)
			assert.Equal(t, filepath.Base(got.Device), tt.node)
			assert.Equal(t, int64(1<<20), got.Bps)
			assert.Equal(t, int64(500), got.Iops)
		})
	}
}

func TestResolveIOFailsClosedForAnUnknownDeviceAndSkipsOnlyMemory(t *testing.T) {
	_, err := resolveIO(t.TempDir(), config.IO{Device: "/dev/does-not-exist"})
	require.ErrorIs(t, err, ErrIODevice)
	_, err = resolveIO(t.TempDir(), config.IO{Device: "/etc/passwd"})
	require.ErrorIs(t, err, ErrIODevice)
	_, err = resolveIO("/nonexistent-state-dir", config.IO{})
	require.ErrorIs(t, err, ErrIODevice)
	var fs unix.Statfs_t
	require.NoError(t, unix.Statfs("/dev/shm", &fs))
	if fs.Type == unix.TMPFS_MAGIC {
		got, err := resolveIO("/dev/shm", config.IO{})
		require.NoError(t, err)
		assert.Empty(t, got.Device, "memory-backed state has no disk I/O to limit")
	}
}

func TestIOArgs(t *testing.T) {
	assert.Empty(t, ioArgs(sandbox.IOLimit{}))
	got := ioArgs(sandbox.IOLimit{Device: "/dev/sda", MajMin: "8:0", Bps: 100, Iops: 7})
	assert.Equal(t, []string{
		"--device-read-bps=/dev/sda:100", "--device-write-bps=/dev/sda:100",
		"--device-read-iops=/dev/sda:7", "--device-write-iops=/dev/sda:7",
	}, got)
	spec, l := testSpec()
	spec.IO = sandbox.IOLimit{Device: "/dev/sda", MajMin: "8:0", Bps: 100, Iops: 7}
	assert.Subset(t, createArgs(spec, l, "/seccomp.json", "id"), got)
	spec.IO = sandbox.IOLimit{}
	assert.NotContains(t, createArgs(spec, l, "/seccomp.json", "id"), "--device-read-bps=/dev/sda:100")
}
