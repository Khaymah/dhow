package installer

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/backup"
)

const timerAnswers = ciAnswers + "daily_backup: true\n"

func installedWithTimer(t *testing.T) *fakeSys {
	t.Helper()
	f := liveHost(debianHost())
	f.put("/root/answers.yaml", timerAnswers, 0o600)
	app, out := newApp(f, "")
	require.NoError(t, app.Install(context.Background(), InstallOptions{Answers: "/root/answers.yaml", Yes: true}), out.String())
	return f
}

func TestInstallWritesAPrivateBackupKeyThatTheBackupCommandAccepts(t *testing.T) {
	f, out := installedHost(t)
	info, err := f.Stat(BackupKeyPath)
	require.NoError(t, err)
	assert.Equal(t, uint32(0o600), uint32(info.Mode.Perm()))
	assert.Equal(t, 0, info.UID)
	content := f.content(BackupKeyPath)
	assert.Regexp(t, regexp.MustCompile(`^[0-9a-f]{64}\n$`), content)
	key, err := backup.ParseKey([]byte(content), BackupKeyPath)
	require.NoError(t, err)
	assert.Len(t, key, backup.KeySize)
	assert.NotEqual(t, f.content(SecretKeyPath), content, "the backup key is never the secret key")
	assert.NotContains(t, out.String(), strings.TrimSpace(content))
	for _, c := range f.commands {
		assert.NotContains(t, c, strings.TrimSpace(content))
	}
	assert.NotContains(t, f.content(AnswersPath), strings.TrimSpace(content))
	assert.False(t, f.has(BackupUnitPath), "the timer is off unless the answers ask for it")
	assert.False(t, f.has(BackupTimerPath))
}

func TestInstallRerunNeverChangesTheBackupKey(t *testing.T) {
	f, _ := installedHost(t)
	require.NoError(t, f.WriteFile(BackupKeyPath, []byte(strings.Repeat("ab12", 16)+"\n"), modeRootPrivate))
	f.commands = nil
	app, out := newApp(f, "")
	require.NoError(t, app.Install(context.Background(), InstallOptions{Answers: "/root/answers.yaml", Yes: true}), out.String())
	assert.Equal(t, strings.Repeat("ab12", 16)+"\n", f.content(BackupKeyPath))
}

func TestInstallCreatesTheBackupKeyOnAnOlderInstall(t *testing.T) {
	f, _ := installedHost(t)
	require.NoError(t, f.Remove(BackupKeyPath))
	app, out := newApp(f, "")
	require.NoError(t, app.Install(context.Background(), InstallOptions{Answers: "/root/answers.yaml", Yes: true}), out.String())
	assert.True(t, f.has(BackupKeyPath))
}

func TestComposeInstallPlansARootOwnedBackupKey(t *testing.T) {
	f := debianHost()
	f.bins["docker"] = true
	f.ok["docker info --format {{.ServerVersion}}"] = true
	f.ok["docker compose version"] = true
	plan := build(t, f, "mode: compose\ndomain: dhow.example.com\ndatabase: {mode: install}\nproxy: {kind: none}\n", nil)
	var found bool
	for _, s := range plan.Steps {
		if len(s.Files) == 1 && s.Files[0] == ComposeBackup {
			found = true
			require.NoError(t, s.Apply(context.Background()))
		}
	}
	require.True(t, found, "the Compose plan has a step for %s", ComposeBackup)
	info, err := f.Stat(ComposeBackup)
	require.NoError(t, err)
	assert.Equal(t, uint32(0o600), uint32(info.Mode.Perm()))
	assert.Equal(t, 0, info.UID, "the container never reads the backup key, so root owns it")
	assert.Equal(t, ComposeSecrets+"/dhow-backup-key", ComposeBackup)
	assert.NotContains(t, string(ComposeFile), "dhow-backup-key", "the key is never mounted into the container")
}

func TestDoctorChecksTheBackupKey(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		f, _ := installedHost(t)
		app, out := newApp(f, "")
		require.NoError(t, app.Doctor(context.Background(), DoctorOptions{}), out.String())
		assert.Contains(t, out.String(), "The backup key is present and valid")
	})
	t.Run("missing is created by the fix and never touched otherwise", func(t *testing.T) {
		f, _ := installedHost(t)
		require.NoError(t, f.Remove(BackupKeyPath))
		app, out := newApp(f, "")
		require.ErrorIs(t, app.Doctor(context.Background(), DoctorOptions{}), ErrUnhealthy)
		assert.Contains(t, out.String(), BackupKeyPath)
		assert.False(t, f.has(BackupKeyPath))
		app, out = newApp(f, "")
		require.NoError(t, app.Doctor(context.Background(), DoctorOptions{Fix: true}), out.String())
		assert.Equal(t, uint32(0o600), uint32(f.files[BackupKeyPath].mode.Perm))
	})
	t.Run("open to other users", func(t *testing.T) {
		f, _ := installedHost(t)
		f.files[BackupKeyPath].mode = FileMode{Perm: 0o644}
		d := doctorFor(f, Answers{Mode: ModeNative})
		finding := d.backupKey()
		assert.Equal(t, SeverityFail, finding.Severity)
		assert.Contains(t, finding.Detail, BackupKeyPath+" 0644")
		require.NotNil(t, finding.Fix)
		assert.Contains(t, finding.Fix.Commands[0], "chown 0:0 "+BackupKeyPath)
		require.NoError(t, finding.Fix.Apply(context.Background()))
		assert.Equal(t, uint32(0o600), uint32(f.files[BackupKeyPath].mode.Perm))
	})
	t.Run("not owned by root", func(t *testing.T) {
		f, _ := installedHost(t)
		f.files[BackupKeyPath].mode = FileMode{Perm: 0o600, Owner: "1000", Group: "1000"}
		finding := doctorFor(f, Answers{Mode: ModeNative}).backupKey()
		assert.Equal(t, SeverityFail, finding.Severity)
		assert.Contains(t, finding.Detail, "uid=1000")
	})
	t.Run("a symbolic link", func(t *testing.T) {
		f, _ := installedHost(t)
		f.files[BackupKeyPath].link = true
		finding := doctorFor(f, Answers{Mode: ModeNative}).backupKey()
		assert.Equal(t, SeverityFail, finding.Severity)
		assert.Nil(t, finding.Fix, "doctor never replaces a key file that is there")
	})
	t.Run("a key the backup command would refuse", func(t *testing.T) {
		f, _ := installedHost(t)
		f.put(BackupKeyPath, strings.Repeat("00", 32)+"\n", 0o600)
		finding := doctorFor(f, Answers{Mode: ModeNative}).backupKey()
		assert.Equal(t, SeverityFail, finding.Severity)
		assert.Nil(t, finding.Fix)
		assert.NotContains(t, finding.Detail, strings.Repeat("00", 32))
	})
	t.Run("compose reads the secrets directory", func(t *testing.T) {
		f, _ := installedHost(t)
		f.put(ComposeBackup, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f\n", 0o600)
		assert.Equal(t, SeverityOK, doctorFor(f, Answers{Mode: ModeCompose}).backupKey().Severity)
		f.files[ComposeBackup].mode = modeContainer
		assert.Equal(t, SeverityFail, doctorFor(f, Answers{Mode: ModeCompose}).backupKey().Severity)
	})
	t.Run("compose accepts the user that ran init.sh and nobody else", func(t *testing.T) {
		f, _ := installedHost(t)
		f.put(ComposeBackup, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f\n", 0o600)
		f.files[ComposeBackup].mode = FileMode{Perm: 0o600, Owner: "1000", Group: "1000"}
		f.files[ComposeSecrets] = &fakeFile{mode: FileMode{Perm: 0o700, Owner: "1000", Group: "1000"}, dir: true}
		assert.Equal(t, SeverityOK, doctorFor(f, Answers{Mode: ModeCompose}).backupKey().Severity, "the key belongs to the owner of the secrets directory")
		f.files[ComposeBackup].mode = FileMode{Perm: 0o600, Owner: "65532", Group: "65532"}
		assert.Equal(t, SeverityFail, doctorFor(f, Answers{Mode: ModeCompose}).backupKey().Severity, "the container user is never the owner")
	})
}

func TestTheDailyTimerIsOffUnlessAsked(t *testing.T) {
	f := installedWithTimer(t)
	assert.Equal(t, string(BackupUnitFile), f.content(BackupUnitPath))
	assert.Equal(t, string(BackupTimerFile), f.content(BackupTimerPath))
	assert.True(t, f.ran("systemctl enable --now dhow-backup.timer"))
	assert.False(t, f.ran("systemctl start dhow-backup.service"), "installing the timer never takes a backup by itself")
	a, err := ParseInstalledAnswers(strings.NewReader(f.content(AnswersPath)), true)
	require.NoError(t, err)
	assert.True(t, a.DailyBackup)

	f.commands = nil
	app, out := newApp(f, "")
	require.NoError(t, app.Install(context.Background(), InstallOptions{Answers: "/root/answers.yaml", Yes: true}), out.String())
	assert.False(t, f.ran("systemctl enable --now dhow-backup.timer"), "a second run changes nothing")

	f.put("/root/answers.yaml", ciAnswers, 0o600)
	app, out = newApp(f, "")
	require.NoError(t, app.Install(context.Background(), InstallOptions{Answers: "/root/answers.yaml", Yes: true}), out.String())
	assert.True(t, f.ran("systemctl disable --now dhow-backup.timer"))
	assert.False(t, f.has(BackupUnitPath))
	assert.False(t, f.has(BackupTimerPath))
	assert.True(t, f.has(BackupKeyPath), "turning the timer off never removes the key")
}

func TestComposeRejectsTheDailyTimer(t *testing.T) {
	_, err := ParseAnswers(strings.NewReader("mode: compose\ndomain: dhow.example.com\ndatabase: {mode: install}\nproxy: {kind: none}\ndaily_backup: true\n"))
	require.ErrorIs(t, err, ErrInvalidAnswers)
	assert.Contains(t, err.Error(), "daily_backup")
}

func TestInterviewAsksForTheTimerOnlyOnNative(t *testing.T) {
	det := Detect(context.Background(), debianHost())
	m := NewMessages(LangEn)
	for in, want := range map[string]bool{"y\n": true, "\n": false, "n\n": false} {
		var out strings.Builder
		iv := Interview{P: NewPrompter(strings.NewReader(in), &out, -1, m), M: m, Det: det, Out: &out}
		a := DefaultAnswers()
		require.NoError(t, iv.askBackup(&a))
		assert.Equal(t, want, a.DailyBackup, in)
	}
	var out strings.Builder
	iv := Interview{P: NewPrompter(strings.NewReader(""), &out, -1, m), M: m, Det: det, Out: &out}
	a := DefaultAnswers()
	a.Mode, a.DailyBackup = ModeCompose, true
	require.NoError(t, iv.askBackup(&a))
	assert.False(t, a.DailyBackup)
	assert.Empty(t, out.String(), "Compose is not asked")
}

func TestUninstallRemovesTheTimerButKeepsTheKeyLikeTheOtherCredentials(t *testing.T) {
	f := installedWithTimer(t)
	app, out := newApp(f, "")
	require.NoError(t, app.Uninstall(context.Background(), UninstallOptions{Yes: true}), out.String())
	assert.True(t, f.ran("systemctl disable --now dhow-backup.timer"))
	assert.False(t, f.has(BackupUnitPath))
	assert.False(t, f.has(BackupTimerPath))
	assert.True(t, f.has(BackupKeyPath), "a plain uninstall keeps every credential")

	app, out = newApp(f, PurgePhrase+"\n")
	require.NoError(t, app.Uninstall(context.Background(), UninstallOptions{Purge: true}), out.String())
	assert.False(t, f.has(BackupKeyPath), "purge deletes the credentials directory")
}

func TestTheBackupMessagesReadInArabicToo(t *testing.T) {
	m := NewMessages(LangAr)
	assert.Contains(t, m.T(KeyAskBackup), "dhow-backup.timer")
	assert.Contains(t, m.T(KeyAdviceBackupKeyNew), "المفتاح")
}
