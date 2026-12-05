package updater

import (
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
)

const (
	PathMotd      = "/etc/motd.d/50-dhow-update"
	motdMode      = 0o644
	motdHeader    = "Dhow: the last update needs attention and dhow is stopped. Run these commands as root:\n"
	motdIndent    = "  "
	maxMotdBytes  = 2 << 10
	motdLineLimit = 160
)

func motdText(commands []string) []byte {
	var b strings.Builder
	b.WriteString(motdHeader)
	for _, c := range commands {
		if len(c) > motdLineLimit {
			continue
		}
		b.WriteString(motdIndent + c + "\n")
	}
	if b.Len() > maxMotdBytes {
		return []byte(b.String()[:maxMotdBytes])
	}
	return []byte(b.String())
}

func syncMotd(path string, st Status) error {
	if path == "" {
		return nil
	}
	root, err := openRoot(filepath.Dir(path))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	name := filepath.Base(path)
	if len(st.Commands) == 0 {
		err = root.Remove(name)
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return errors.Join(err, root.Close())
	}
	return errors.Join(writeAtomic(root, name, motdText(st.Commands), motdMode), root.Close())
}

func (s DiskStore) noteMotd(st Status) {
	if err := syncMotd(s.MotdPath, st); err != nil {
		slog.Warn("the login notice about the update was not written", "error", err)
	}
}
