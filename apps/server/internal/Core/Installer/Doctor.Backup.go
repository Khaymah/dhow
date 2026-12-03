package installer

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/Khaymah/dhow/internal/backup"
)

const backupKeyPrivateBits = 0o077

func (d Doctor) backupKeyFile() string {
	if d.A.Mode == ModeCompose {
		return ComposeBackup
	}
	return BackupKeyPath
}

func (d Doctor) backupKeyOwned(path string, uid int) bool {
	if uid == 0 {
		return true
	}
	if d.A.Mode != ModeCompose {
		return false
	}
	dir, err := d.Sys.Lstat(filepath.Dir(path))
	return err == nil && dir.IsDir && dir.UID == uid
}

func (d Doctor) backupKey() Finding {
	path := d.backupKeyFile()
	title := d.M.T(KeyCheckBackupKey)
	failed := func(detail string) Finding {
		return Finding{Severity: SeverityFail, Title: title, Detail: detail, Advice: d.M.T(KeyAdviceBackupKey)}
	}
	info, err := d.Sys.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		fix := SecretFileStep(d.Sys, d.M.T(KeyFixBackupKey), path, generateSecretKey)
		fix.Done = nil
		return Finding{Severity: SeverityWarn, Title: title, Detail: path + ": " + d.M.T(KeyBackupKeyMissing), Advice: d.M.T(KeyAdviceBackupKeyNew), Fix: &fix}
	}
	if err != nil {
		return failed(path + ": " + err.Error())
	}
	if info.Mode&fs.ModeSymlink != 0 || info.IsDir {
		return failed(path + " " + d.M.T(KeyBackupKeyNotFile))
	}
	if info.Mode.Perm()&backupKeyPrivateBits != 0 || !d.backupKeyOwned(path, info.UID) || info.Mode.Perm() != modeRootPrivate.Perm {
		return d.privateFilePermissions(path, 0, info)
	}
	data, err := d.Sys.ReadFile(path)
	if err != nil {
		return failed(path + ": " + err.Error())
	}
	defer clear(data)
	key, err := backup.ParseKey(data, path)
	if err != nil {
		return failed(fmt.Sprint(err))
	}
	clear(key)
	return ok(title)
}
