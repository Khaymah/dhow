package main

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	"github.com/Khaymah/dhow/internal/backup"
)

func ringAndChecks(t *testing.T) (*keys.Keyring, []backup.KekCheck) {
	t.Helper()
	ring, err := keys.GenerateKeyring(1)
	require.NoError(t, err)
	return ring, []backup.KekCheck{checkOf(t, ring, 1, keys.KekActive)}
}

func TestRestoreThatFailsAfterTheWipeSaysTheDatabaseIsEmpty(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	require.Positive(t, e.tables(e.srcURL))
	args := []string{
		"restore", file, "--key-file", e.keyFile, "--work-dir", e.workDir, "--config-target", filepath.Join(t.TempDir(), "r"),
		"--force", "--confirm", "replace-" + e.srcName, "--pg-restore", e.pgRestore + " --role=no_such_role_for_the_test",
	}
	_, err := e.run(args...)
	require.ErrorIs(t, err, errRestoreWiped)
	assert.Equal(t, exitRestoreWiped, exitCode(err))
	assert.Contains(t, err.Error(), "EMPTY")
	assert.Contains(t, err.Error(), "run the same restore command again")
	assert.Zero(t, e.tables(e.srcURL), "the wipe really happened, so the message is true")
}

func TestRestoreChecksTheDumpIsReadableBeforeItWipesAnything(t *testing.T) {
	e := newBackupEnv(t)
	ring, checks := ringAndChecks(t)
	file := forgeBackup(t, e, ring, checks, []byte("this is not a pg_dump archive"), func(*backup.Manifest) {})
	before := e.tables(e.srcURL)
	_, err := e.run(e.restoreArgs(file, "--config-target", filepath.Join(t.TempDir(), "r"), "--force", "--confirm", "replace-"+e.srcName)...)
	require.Error(t, err)
	require.NotErrorIs(t, err, errRestoreWiped)
	assert.Contains(t, err.Error(), "nothing was changed")
	assert.Equal(t, before, e.tables(e.srcURL))
}

func TestABackupWithoutADatabasePartIsRefusedEverywhere(t *testing.T) {
	e := newBackupEnv(t)
	ring, checks := ringAndChecks(t)
	file := forgeBackup(t, e, ring, checks, []byte("x"), func(m *backup.Manifest) { m.Parts = m.Parts[1:] })
	_, err := e.run("verify", file, "--key-file", e.keyFile)
	require.ErrorIs(t, err, backup.ErrManifest)
	assert.Equal(t, 88, exitCode(err))
	before := e.tables(e.srcURL)
	_, err = e.run(e.restoreArgs(file, "--config-target", filepath.Join(t.TempDir(), "r"), "--force", "--confirm", "replace-"+e.srcName)...)
	require.ErrorIs(t, err, backup.ErrManifest)
	assert.Equal(t, before, e.tables(e.srcURL), "the database is untouched")
}

func TestAForgedConfigRootCannotAimTheRestoreAtASystemPath(t *testing.T) {
	e := newBackupEnv(t)
	ring, checks := ringAndChecks(t)
	for _, path := range []string{
		"/etc/cron.d", "/etc", "/usr/local/bin", "/proc/sys/x", "/etc/dhow/../cron.d/x", "/x", "/root/.bashrc", "/root/.profile",
		"/home/ops/.ssh/authorized_keys", "/var/lib/cloud/scripts", "/var/lib/systemd/x", "/opt/x", "/srv/x", "/var/www/x",
		"/var/run/systemd/system", "/etc/dhow2", "/etc/dhow/../../root/.bashrc",
	} {
		t.Run(path, func(t *testing.T) {
			file := forgeBackup(t, e, ring, checks, []byte("x"), func(m *backup.Manifest) {
				m.ConfigRoots[0].SourcePath = path
				m.ConfigRoots[0].Directory = !strings.HasPrefix(path, "/root/.")
			})
			e.dbURL = e.dstURL
			_, err := e.run(e.restoreArgs(file, "--in-place", "--force", "--confirm", "replace-"+e.dstName)...)
			if strings.Contains(path, "..") {
				require.ErrorIs(t, err, backup.ErrManifest)
			} else {
				require.ErrorIs(t, err, errConfigDestination)
				assert.Equal(t, exitRestoreRefused, exitCode(err))
			}
			assert.Zero(t, e.tables(e.dstURL))
			for _, made := range []string{"/opt/x", "/srv/x", "/var/www/x"} {
				assert.NoDirExists(t, made)
			}
		})
	}
}

func TestARestoreNeverFollowsASymbolicLinkInTheDestination(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	e.dbURL = e.dstURL
	outside := t.TempDir()
	linkedRoot := filepath.Join(t.TempDir(), "target")
	require.NoError(t, os.MkdirAll(linkedRoot, 0o700))
	require.NoError(t, os.Symlink(outside, filepath.Join(linkedRoot, "c0")))
	_, err := e.run(e.restoreArgs(file, "--config-target", linkedRoot)...)
	require.ErrorIs(t, err, errConfigDestination)

	inner := filepath.Join(t.TempDir(), "target")
	require.NoError(t, os.MkdirAll(filepath.Join(inner, "c0"), 0o700))
	require.NoError(t, os.Symlink(outside, filepath.Join(inner, "c0", "credentials")))
	_, err = e.run(e.restoreArgs(file, "--config-target", inner)...)
	require.ErrorIs(t, err, errConfigDestination)
	assert.Zero(t, e.tables(e.dstURL), "the database is untouched")
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries, "nothing was written through the link")
}

func tarFile(t *testing.T, headers ...*tar.Header) *os.File {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range headers {
		require.NoError(t, tw.WriteHeader(h))
		_, err := tw.Write(make([]byte, h.Size))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	f, err := os.Create(filepath.Join(t.TempDir(), "config.tar"))
	require.NoError(t, err)
	_, err = f.Write(buf.Bytes())
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, f.Close()) })
	return f
}

func TestARestoreRefusesTarEntriesThatLeaveTheirRoot(t *testing.T) {
	roots := []backup.ConfigRoot{{Name: "c0", SourcePath: "/srv/dhow/etc", Directory: true}}
	file := func(name string) *tar.Header {
		return &tar.Header{Name: name, Mode: 0o600, Size: 1, Typeflag: tar.TypeReg}
	}
	tests := []struct {
		name string
		h    *tar.Header
	}{
		{"an absolute path", file("/etc/passwd")},
		{"a parent step", file("c0/../../x")},
		{"a parent step first", file("../c0/x")},
		{"a dot step", file("c0/./x")},
		{"a backslash", file(`c0\x`)},
		{"another root", file("c9/x")},
		{"a symbolic link", &tar.Header{Name: "c0/link", Typeflag: tar.TypeSymlink, Linkname: "/etc"}},
		{"a hard link", &tar.Header{Name: "c0/link", Typeflag: tar.TypeLink, Linkname: "c0/x"}},
		{"a device", &tar.Header{Name: "c0/dev", Typeflag: tar.TypeChar}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := planConfigRestore(tarFile(t, tt.h), roots, t.TempDir())
			require.ErrorIs(t, err, errConfigName)
		})
	}
	items, _, err := planConfigRestore(tarFile(t, file("c0/ok")), roots, t.TempDir())
	require.NoError(t, err)
	assert.Len(t, items, 1)
}

func TestACommandNeverPutsThePasswordInTheArgumentList(t *testing.T) {
	const password = "s3cret-pw-for-the-test"
	target, err := newPgTarget("postgres://dhow:" + password + "@db.example:5432/dhow?sslmode=require")
	require.NoError(t, err)
	for _, args := range [][]string{target.dumpArgs(), target.restoreArgs()} {
		assert.NotContains(t, strings.Join(args, " "), password)
		assert.Contains(t, strings.Join(args, " "), "dhow@db.example")
	}
	assert.Contains(t, config.BackupChildEnv(target.password, "pg_dump"), "PGPASSWORD="+password)
	for _, bad := range []string{"password", "PASSWORD", "sslpassword"} {
		_, err := newPgTarget("postgres://dhow@db.example/dhow?" + bad + "=" + password)
		require.ErrorIs(t, err, errPgPassword, bad)
		assert.NotContains(t, err.Error(), password)
	}
	_, err = newPgTarget("mysql://dhow@db.example/dhow")
	require.ErrorIs(t, err, errDatabaseDB)
}

func TestToolErrorsNeverCarryRowData(t *testing.T) {
	raw := strings.Join([]string{
		`pg_restore: error: could not execute query: ERROR:  duplicate key value violates unique constraint "k"`,
		`DETAIL:  Key (Id)=(0198f5d2-secret-value) already exists.`,
		`pg_restore: error: COPY failed: invalid input syntax for type integer: "hunter2" (SQLSTATE 22P02)`,
		`CONTEXT:  COPY DataKeys, line 3: "sealed-value-bytes-0123456789abcdef"`,
		`pg_restore: error: connection to server at "db" failed: FATAL:  password authentication failed`,
	}, "\n")
	got := surfaced(pgRestoreCmd, raw)
	assert.Contains(t, got, "SQLSTATE 22P02")
	assert.Contains(t, got, "authentication failed")
	assert.Contains(t, got, "not printed because it can contain row data")
	for _, leak := range []string{"sealed-value-bytes", "0198f5d2", "hunter2", "CONTEXT", "DETAIL", "unique constraint", "COPY"} {
		assert.NotContains(t, got, leak)
	}
	assert.Contains(t, surfaced(pgRestoreCmd, "nothing useful"), "no error class")
	dump := surfaced("pg_dump", "pg_dump: error: connection to server failed\nDETAIL: x\nCONTEXT: y\n"+strings.Repeat("z", 400))
	assert.Equal(t, "pg_dump: error: connection to server failed", dump, "a dump only reads, so its error lines carry no row values")
}

func TestVerifyAndRestoreRefuseABackupWithNoKeyringEntry(t *testing.T) {
	e := newBackupEnv(t)
	ring, checks := ringAndChecks(t)
	file := forgeBackup(t, e, ring, checks, []byte("x"), func(m *backup.Manifest) { m.KeyringEntry = "" })
	_, err := e.run("verify", file, "--key-file", e.keyFile)
	require.ErrorIs(t, err, errBackupHasNoKR)
	assert.Equal(t, exitNoKeyring, exitCode(err))
	e.dbURL = e.dstURL
	_, err = e.run(e.restoreArgs(file, "--config-target", filepath.Join(t.TempDir(), "r"))...)
	require.ErrorIs(t, err, errBackupHasNoKR)
	assert.Zero(t, e.tables(e.dstURL))
}

func TestStaleStagingDirectoriesAreSweptAndNothingElse(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	now := e.host().Now()
	mk := func(dir, name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(p, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(p, "database.pgdump"), []byte("x"), 0o600))
		require.NoError(t, os.Chtimes(p, now.Add(-age), now.Add(-age)))
		return p
	}
	e.freeBytes = func(string) (uint64, error) { return 1, nil }
	for _, dir := range []string{e.outDir, e.workDir} {
		old := mk(dir, ".staging-111", 48*time.Hour)
		fresh := mk(dir, ".staging-222", time.Hour)
		foreign := mk(dir, ".staging-abc", 48*time.Hour)
		named := mk(dir, "photos", 48*time.Hour)
		if dir == e.outDir {
			_, err := e.run("create", "--out", dir, "--config", e.cfgDir, "--key-file", e.keyFile)
			require.ErrorIs(t, err, errNoSpace)
		} else {
			_, err := e.run(e.restoreArgs(file, "--config-target", t.TempDir())...)
			require.ErrorIs(t, err, errNoSpace)
		}
		assert.NoDirExists(t, old, "an old staging directory of the tool is removed")
		assert.DirExists(t, fresh, "a recent one may be in use")
		assert.DirExists(t, foreign, "a name the tool does not make is left alone")
		assert.DirExists(t, named)
	}
	assert.FileExists(t, file)
}

func TestRestoreStagesInALocalDirectoryByDefault(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	var asked []string
	e.freeBytes = func(p string) (uint64, error) {
		asked = append(asked, p)
		return 1, nil
	}
	_, err := e.run("restore", file, "--key-file", e.keyFile, "--config-target", t.TempDir())
	require.ErrorIs(t, err, errNoSpace)
	assert.Equal(t, []string{config.DefaultBackupDir}, asked)
	assert.NotEqual(t, filepath.Dir(file), config.DefaultBackupDir)
}

func TestInPlaceAcceptsOnlyTheConfigDirectoryAndTheRootsTheOperatorNames(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	e.dbURL = e.dstURL
	e.hostConfig = "/nonexistent-allowed/dhow"
	_, err := e.run(e.restoreArgs(file, "--in-place", "--force", "--confirm", "replace-"+e.dstName)...)
	require.ErrorIs(t, err, errConfigDestination)
	assert.Equal(t, exitRestoreRefused, exitCode(err))
	assert.Zero(t, e.tables(e.dstURL))
	out, err := e.run(e.restoreArgs(file, "--in-place", "--in-place-root", filepath.Dir(e.cfgDir), "--force", "--confirm", "replace-"+e.dstName)...)
	require.NoError(t, err, out)
	assert.Equal(t, markerText, e.marker(e.dstURL))
	_, err = e.run(e.restoreArgs(file, "--config-target", t.TempDir(), "--in-place-root", filepath.Dir(e.cfgDir))...)
	require.ErrorIs(t, err, errConfigWhere)
	for _, root := range []string{"", ".", "relative/dir"} {
		_, err = e.run(e.restoreArgs(file, "--in-place", "--in-place-root", root, "--force", "--confirm", "replace-"+e.dstName)...)
		require.ErrorIs(t, err, errConfigDestination, root)
		assert.Equal(t, exitRestoreRefused, exitCode(err), root)
	}
}

func TestAnAllowedRootSwappedForALinkWhileTheDatabaseRestoresIsNotFollowed(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	stage, plan := stagedPlan(t, filepath.Join(base, "etc"))
	plan.inPlaceRoots = []string{base}
	require.NoError(t, recheckInPlace(plan))
	require.NoError(t, os.Symlink(outside, filepath.Join(base, "etc")))
	_, err := applyAfterRestore(stage, plan)
	require.ErrorIs(t, err, errConfigAfterRestore)
	require.ErrorIs(t, err, errConfigDestination)
	assert.Equal(t, exitConfigWrite, exitCode(asBackupError(err)))
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestAWorkDirectoryThatAppearsBetweenTheCheckAndItsUseIsCheckedAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "work")
	require.NoError(t, checkWorkDir(dir, true))
	require.Error(t, checkWorkDir(dir, false))
	require.NoError(t, os.Mkdir(dir, 0o755))
	require.NoError(t, os.Chmod(dir, 0o755))
	require.ErrorIs(t, checkWorkDir(dir, false), errWorkDir)
	require.NoError(t, os.Chmod(dir, 0o700))
	require.NoError(t, checkWorkDir(dir, false))
}

func TestInPlaceRefusesASymbolicLinkInAnAncestor(t *testing.T) {
	e := newBackupEnv(t)
	ring, checks := ringAndChecks(t)
	base := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(base, "real", "dhow"), 0o700))
	require.NoError(t, os.Symlink(filepath.Join(base, "real"), filepath.Join(base, "link")))
	file := forgeBackup(t, e, ring, checks, []byte("x"), func(m *backup.Manifest) {
		m.ConfigRoots[0].SourcePath = filepath.Join(base, "link", "dhow")
	})
	e.dbURL = e.dstURL
	_, err := e.run(e.restoreArgs(file, "--in-place", "--in-place-root", base, "--force", "--confirm", "replace-"+e.dstName)...)
	require.ErrorIs(t, err, errConfigDestination)
	assert.Contains(t, err.Error(), "symbolic link")
	assert.Zero(t, e.tables(e.dstURL))
}

func TestPlanningStopsOnWhatCannotBeWrittenBeforeTheDatabaseIsTouched(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	e.dbURL = e.dstURL
	target := filepath.Join(t.TempDir(), "target")
	require.NoError(t, os.MkdirAll(target, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(target, "c0"), []byte("a file"), 0o600))
	_, err := e.run(e.restoreArgs(file, "--config-target", target)...)
	require.ErrorIs(t, err, errConfigConflict)
	assert.Equal(t, exitRestoreRefused, exitCode(err))
	assert.Zero(t, e.tables(e.dstURL))

	deeper := filepath.Join(t.TempDir(), "target")
	require.NoError(t, os.MkdirAll(filepath.Join(deeper, "c0"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(deeper, "c0", "credentials"), []byte("a file"), 0o600))
	_, err = e.run(e.restoreArgs(file, "--config-target", deeper)...)
	require.ErrorIs(t, err, errConfigConflict)

	blocked := filepath.Join(t.TempDir(), "plain-file")
	require.NoError(t, os.WriteFile(blocked, []byte("x"), 0o600))
	_, err = e.run(e.restoreArgs(file, "--config-target", filepath.Join(blocked, "inside"))...)
	require.Error(t, err)
	assert.Equal(t, exitRestoreRefused, exitCode(err))
	assert.Zero(t, e.tables(e.dstURL))
}

func stagedPlan(t *testing.T, target string) (string, restorePlan) {
	t.Helper()
	roots := []backup.ConfigRoot{{Name: "c0", SourcePath: "/srv/dhow/etc", Directory: true}}
	f := tarFile(t,
		&tar.Header{Name: "c0/", Mode: 0o700, Typeflag: tar.TypeDir},
		&tar.Header{Name: "c0/credentials/", Mode: 0o700, Typeflag: tar.TypeDir},
		&tar.Header{Name: "c0/credentials/dhow-keyring", Mode: 0o600, Size: 4, Typeflag: tar.TypeReg},
	)
	stage := t.TempDir()
	require.NoError(t, os.Rename(f.Name(), filepath.Join(stage, backup.PartConfig)))
	cfg, err := os.Open(filepath.Join(stage, backup.PartConfig))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, cfg.Close()) })
	items, _, err := planConfigRestore(cfg, roots, target)
	require.NoError(t, err)
	return stage, restorePlan{items: items, destinations: []string{filepath.Join(target, "c0")}}
}

func TestAConfigWriteThatFailsAfterTheDatabaseIsRestoredIsReportedWithThePaths(t *testing.T) {
	target := t.TempDir()
	stage, plan := stagedPlan(t, target)
	require.NoError(t, os.MkdirAll(filepath.Join(target, "c0"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(target, "c0", "credentials"), []byte("appeared after the plan"), 0o600))
	_, err := applyAfterRestore(stage, plan)
	require.ErrorIs(t, err, errConfigAfterRestore)
	assert.Contains(t, err.Error(), "database WAS restored")
	assert.Contains(t, err.Error(), filepath.Join(target, "c0"))
	assert.Equal(t, exitConfigWrite, exitCode(asBackupError(err)))
}

func TestABaseSwappedForALinkAfterPlanningIsNotFollowed(t *testing.T) {
	target := t.TempDir()
	outside := t.TempDir()
	stage, plan := stagedPlan(t, target)
	require.NoError(t, os.Symlink(outside, filepath.Join(target, "c0")))
	_, err := applyAfterRestore(stage, plan)
	require.ErrorIs(t, err, errConfigAfterRestore)
	require.ErrorIs(t, err, errConfigDestination)
	assert.Equal(t, exitConfigWrite, exitCode(asBackupError(err)))
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries)
	require.ErrorIs(t, ensureBase(filepath.Join(target, "c0")), errConfigDestination)
}

func TestARestoreWorkDirectoryMustBePrivate(t *testing.T) {
	e := newBackupEnv(t)
	file := e.create()
	require.NoError(t, os.MkdirAll(e.workDir, 0o755))
	require.NoError(t, os.Chmod(e.workDir, 0o755))
	_, err := e.run(e.restoreArgs(file, "--config-target", t.TempDir())...)
	require.ErrorIs(t, err, errWorkDir)
	require.NoError(t, os.Chmod(e.workDir, 0o700))
	_, err = e.run(e.restoreArgs(file, "--config-target", filepath.Join(t.TempDir(), "x"))...)
	require.NotErrorIs(t, err, errWorkDir)
}
