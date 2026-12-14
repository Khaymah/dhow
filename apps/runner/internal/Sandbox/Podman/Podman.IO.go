package podman

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
	sandbox "github.com/Khaymah/dhow/apps/runner/internal/Sandbox"
)

const (
	sysDevBlock = "/sys/dev/block"
	devBlockDir = "/dev/block"
)

var ErrIODevice = errors.New("the runner cannot find the disk behind its state directory to put an I/O limit on")

func resolveIO(stateDir string, cfg config.IO) (sandbox.IOLimit, error) {
	if cfg.Bps <= 0 {
		cfg.Bps = config.DefaultIOBps
	}
	if cfg.Iops <= 0 {
		cfg.Iops = config.DefaultIOIops
	}
	rdev, inMemory, err := backingDevice(stateDir, cfg.Device)
	if err != nil {
		return sandbox.IOLimit{}, err
	}
	if inMemory {
		return sandbox.IOLimit{}, nil
	}
	return ioLimitFor(sysDevBlock, devBlockDir, rdev, cfg)
}

func backingDevice(stateDir, override string) (uint64, bool, error) {
	var st unix.Stat_t
	if override != "" {
		if err := unix.Stat(override, &st); err != nil {
			return 0, false, fmt.Errorf("%w: %s: %w", ErrIODevice, config.EnvIODevice, err)
		}
		if st.Mode&unix.S_IFMT != unix.S_IFBLK {
			return 0, false, fmt.Errorf("%w: %s is not a block device (%s)", ErrIODevice, override, config.EnvIODevice)
		}
		return st.Rdev, false, nil
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(stateDir, &fs); err != nil {
		return 0, false, fmt.Errorf("%w: %w", ErrIODevice, err)
	}
	if fs.Type == unix.TMPFS_MAGIC || fs.Type == unix.RAMFS_MAGIC {
		return 0, true, nil
	}
	if err := unix.Stat(stateDir, &st); err != nil {
		return 0, false, fmt.Errorf("%w: %w", ErrIODevice, err)
	}
	return st.Dev, false, nil
}

func ioLimitFor(sysRoot, devRoot string, rdev uint64, cfg config.IO) (sandbox.IOLimit, error) {
	major, minor, err := wholeDisk(sysRoot, unix.Major(rdev), unix.Minor(rdev))
	if err != nil {
		return sandbox.IOLimit{}, err
	}
	majMin := fmt.Sprintf("%d:%d", major, minor)
	path, err := filepath.EvalSymlinks(filepath.Join(devRoot, majMin))
	if err != nil {
		return sandbox.IOLimit{}, fmt.Errorf("%w: no device node for %s: %w", ErrIODevice, majMin, err)
	}
	if !filepath.IsAbs(path) || strings.Contains(path, ":") {
		return sandbox.IOLimit{}, fmt.Errorf("%w: the device node %q cannot be passed to Podman", ErrIODevice, path)
	}
	return sandbox.IOLimit{Device: path, MajMin: majMin, Bps: cfg.Bps, Iops: cfg.Iops}, nil
}

func wholeDisk(sysRoot string, major, minor uint32) (uint32, uint32, error) {
	dir, err := filepath.EvalSymlinks(filepath.Join(sysRoot, fmt.Sprintf("%d:%d", major, minor)))
	if err != nil {
		return 0, 0, fmt.Errorf("%w: device %d:%d is not a block device; set %s to the disk the state directory is on: %w", ErrIODevice, major, minor, config.EnvIODevice, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "partition")); errors.Is(err, os.ErrNotExist) {
		return major, minor, nil
	} else if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrIODevice, err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(dir), "dev"))
	if err != nil {
		return 0, 0, fmt.Errorf("%w: read the disk of partition %d:%d: %w", ErrIODevice, major, minor, err)
	}
	var wm, wn uint32
	if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d:%d", &wm, &wn); err != nil {
		return 0, 0, fmt.Errorf("%w: read the disk of partition %d:%d: %w", ErrIODevice, major, minor, err)
	}
	return wm, wn, nil
}

func ioArgs(io sandbox.IOLimit) []string {
	if io.Device == "" {
		return nil
	}
	bps, iops := ":"+strconv.FormatInt(io.Bps, 10), ":"+strconv.FormatInt(io.Iops, 10)
	return []string{
		"--device-read-bps=" + io.Device + bps,
		"--device-write-bps=" + io.Device + bps,
		"--device-read-iops=" + io.Device + iops,
		"--device-write-iops=" + io.Device + iops,
	}
}

func verifyIOMax(dir string, io sandbox.IOLimit) []string {
	if io.MajMin == "" {
		return nil
	}
	raw, err := readCgroupFile(dir, "io.max")
	if err != nil {
		return []string{fmt.Sprintf("io.max cannot be read: %v", err)}
	}
	bps, iops := strconv.FormatInt(io.Bps, 10), strconv.FormatInt(io.Iops, 10)
	want := map[string]string{"rbps": bps, "wbps": bps, "riops": iops, "wiops": iops}
	for _, line := range strings.Split(raw, "\n") {
		dev, rest, _ := strings.Cut(line, " ")
		if dev != io.MajMin {
			continue
		}
		got := map[string]string{}
		for _, field := range strings.Fields(rest) {
			if k, v, ok := strings.Cut(field, "="); ok {
				got[k] = v
			}
		}
		var bad []string
		for k, v := range want {
			if got[k] != v {
				bad = append(bad, fmt.Sprintf("io.max %s of %s is %q, not %q", k, io.MajMin, got[k], v))
			}
		}
		return bad
	}
	return []string{fmt.Sprintf("io.max has no limit for %s", io.MajMin)}
}
