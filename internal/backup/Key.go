package backup

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"syscall"
)

const (
	keyFileMaxBytes     = 1024
	keyForbiddenBit     = fs.FileMode(0o077)
	rootUID             = 0
	minDistinctKeyBytes = 20
)

var inheritedPath = regexp.MustCompile(`^/dev/fd/[0-9]+$`)

func ReadKeyFile(path string) ([]byte, error) {
	flags := os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_CLOEXEC
	if !inheritedPath.MatchString(path) {
		flags |= syscall.O_NOFOLLOW
	}
	f, err := os.OpenFile(path, flags, 0) //nolint:gosec // The operator names the key file.
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrKeyFile, path, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrKeyFile, path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrKeyFile, path)
	}
	if info.Mode().Perm()&keyForbiddenBit != 0 {
		return nil, fmt.Errorf("%w: %s is open to other users (mode %04o); run chmod 600 %s", ErrKeyFile, path, info.Mode().Perm(), path)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Geteuid() && st.Uid != rootUID {
		return nil, fmt.Errorf("%w: %s belongs to user %d, not to the user that runs this command or root", ErrKeyFile, path, st.Uid)
	}
	data, err := io.ReadAll(io.LimitReader(f, keyFileMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrKeyFile, path, err)
	}
	defer clear(data)
	return ParseKey(data, path)
}

func ParseKey(data []byte, path string) ([]byte, error) {
	if len(data) > keyFileMaxBytes {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", ErrKeyFile, path, keyFileMaxBytes)
	}
	key := make([]byte, KeySize)
	if len(data) == KeySize {
		copy(key, data)
	} else {
		text := bytes.TrimSuffix(data, []byte("\n"))
		if len(text) != 2*KeySize {
			return nil, fmt.Errorf("%w: %s must hold exactly 32 raw bytes or 64 hex characters", ErrKeyFile, path)
		}
		if _, err := hex.Decode(key, text); err != nil {
			clear(key)
			return nil, fmt.Errorf("%w: %s is not valid hex", ErrKeyFile, path)
		}
	}
	if distinctBytes(key) < minDistinctKeyBytes {
		clear(key)
		return nil, fmt.Errorf("%w: %s holds a key with too little variety; generate a random one", ErrKeyFile, path)
	}
	return key, nil
}

func distinctBytes(b []byte) int {
	var seen [256]bool
	n := 0
	for _, c := range b {
		if !seen[c] {
			seen[c] = true
			n++
		}
	}
	return n
}
