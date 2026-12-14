package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

type IO struct {
	Bps    int64
	Iops   int64
	Device string
}

var ErrIODevice = errors.New("must be an absolute path under /dev/ with no colon, such as /dev/nvme0n1")

func loadIO(getenv func(string) string) (IO, error) {
	var out IO
	var errs []error
	var err error
	out.Bps, err = parseBytesRange(getenv(EnvIOBps), DefaultIOBps, MinIOBps, MaxIOBps)
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", EnvIOBps, err))
	}
	iops, err := parseIntRange(getenv(EnvIOIops), DefaultIOIops, MinIOIops, MaxIOIops)
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", EnvIOIops, err))
	}
	out.Iops = int64(iops)
	out.Device, err = loadIODevice(getenv(EnvIODevice))
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", EnvIODevice, err))
	}
	if len(errs) > 0 {
		return IO{}, errors.Join(errs...)
	}
	return out, nil
}

func loadIODevice(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	clean := filepath.Clean(v)
	if !filepath.IsAbs(clean) || !strings.HasPrefix(clean, DeviceDirPath) || strings.Contains(clean, ":") {
		return "", ErrIODevice
	}
	return clean, nil
}
