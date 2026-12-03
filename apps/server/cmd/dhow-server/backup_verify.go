package main

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"text/tabwriter"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	"github.com/Khaymah/dhow/internal/backup"
)

var (
	reBackupName     = regexp.MustCompile(`^dhow-backup-([A-Za-z0-9._-]+)-(\d{8}T\d{6}Z)\.dhowbak$`)
	errBackupFile    = errors.New("the backup path is not a regular file")
	errKeyringEntry  = errors.New("the keyring entry named by the manifest is not in the config archive")
	errBackupHasNoKR = errors.New("the backup has no keyring entry, so it cannot be restored")
)

func openBackupFile(path string) (*os.File, int64, error) {
	f, err := os.Open(path) //nolint:gosec // The operator names the backup to read.
	if err != nil {
		return nil, 0, fmt.Errorf("open the backup: %w", err)
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, 0, errors.Join(errBackupFile, err, f.Close())
	}
	return f, info.Size(), nil
}

type backupContent struct {
	manifest backup.Manifest
	keyring  []byte
}

func readBackupFile(path string, key []byte, stage string, staged ...string) (content backupContent, retErr error) {
	f, _, err := openBackupFile(path)
	if err != nil {
		return backupContent{}, err
	}
	defer func() { retErr = errors.Join(retErr, f.Close()) }()
	sink := func(m backup.Manifest, p backup.Part, r io.Reader) error {
		target := stage
		if len(staged) > 0 && !slices.Contains(staged, p.Name) {
			target = ""
		}
		data, err := consumePart(target, m, p, r)
		if p.Name == backup.PartConfig {
			content.keyring = data
		}
		return err
	}
	content.manifest, err = backup.Read(f, key, sink)
	if err != nil {
		return backupContent{}, err
	}
	return content, nil
}

func consumePart(stage string, m backup.Manifest, p backup.Part, r io.Reader) (keyring []byte, retErr error) {
	w := io.Discard
	if stage != "" {
		f, err := os.OpenFile(filepath.Join(stage, p.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, backupFilePerm) //nolint:gosec // The part names are fixed by the format.
		if err != nil {
			return nil, fmt.Errorf("create %s: %w", p.Name, err)
		}
		defer func() { retErr = errors.Join(retErr, f.Sync(), f.Close()) }()
		w = f
	}
	src := io.TeeReader(r, w)
	if p.Name == backup.PartConfig && m.KeyringEntry != "" {
		var err error
		if keyring, err = keyringFromTar(src, m.KeyringEntry); err != nil {
			return nil, err
		}
	}
	_, err := io.Copy(io.Discard, src)
	return keyring, err
}

func keyringFromTar(r io.Reader, entry string) ([]byte, error) {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, errKeyringEntry
		}
		if err != nil {
			return nil, fmt.Errorf("%w: the config archive: %w", backup.ErrManifest, err)
		}
		if h.Name != entry || h.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, keys.MaxKeyringBytes+1))
		if err != nil {
			return nil, fmt.Errorf("read the keyring entry: %w", err)
		}
		if len(data) > keys.MaxKeyringBytes {
			return nil, fmt.Errorf("%w: the keyring entry is too large", backup.ErrManifest)
		}
		return data, nil
	}
}

func checkBackupKeyring(ctx context.Context, content backupContent) (*keys.Keyring, error) {
	if content.manifest.KeyringEntry == "" || content.keyring == nil {
		return nil, errBackupHasNoKR
	}
	defer clear(content.keyring)
	ring, err := keys.ParseKeyring(content.keyring)
	if err != nil {
		return nil, err
	}
	if err := checkKeyringAgainstManifest(ctx, ring, content.manifest.Keyring); err != nil {
		ring.Destroy()
		return nil, err
	}
	return ring, nil
}

func verifyBackupFile(ctx context.Context, path string, key []byte) (backup.Manifest, error) {
	content, err := readBackupFile(path, key, "")
	if err != nil {
		return backup.Manifest{}, err
	}
	ring, err := checkBackupKeyring(ctx, content)
	if err != nil {
		return backup.Manifest{}, err
	}
	ring.Destroy()
	return content.manifest, nil
}

func backupVerifyCommand(ctx context.Context, host backupHost, opts backupOptions) error {
	key, err := loadBackupKey(host, opts.KeyFile)
	if err != nil {
		return err
	}
	defer clear(key)
	m, err := verifyBackupFile(ctx, opts.File, key)
	if err != nil {
		return err
	}
	l := &lines{w: host.Out}
	l.printf("Backup is intact: %s", opts.File)
	l.printf("Version %s, schema %d, floor %s, taken %s", m.DhowVersion, m.SchemaVersion, m.SchemaFloor, m.CreatedAt.Format(timestampLayout))
	for _, p := range m.Parts {
		l.printf("Part %s: %d bytes, sha256 %s", p.Name, p.Size, p.Sha256)
	}
	return l.err
}

func backupListCommand(host backupHost, opts backupOptions) error {
	dir, err := outputDir(opts)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	l := &lines{w: host.Out}
	if errors.Is(err, os.ErrNotExist) {
		l.printf("No backups in %s", dir)
		return l.err
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && reBackupName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	tw := tabwriter.NewWriter(host.Out, 0, 4, 2, ' ', 0)
	rows := &lines{w: tw}
	rows.printf("FILE\tVERSION\tTAKEN\tBYTES")
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, name)) //nolint:gosec // The name comes from a directory listing and matched the backup name pattern.
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		parts := reBackupName.FindStringSubmatch(name)
		rows.printf("%s\t%s\t%s\t%d", name, parts[1], parts[2], info.Size())
	}
	if rows.err != nil {
		return rows.err
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("write the output: %w", err)
	}
	l.printf("%d backups in %s", len(names), dir)
	return l.err
}
