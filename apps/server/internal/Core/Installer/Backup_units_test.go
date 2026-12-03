package installer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const operatorTimer = "[Timer]\nOnCalendar=hourly\n"

func TestTurningTheTimerOffLeavesUnitsTheInstallerDidNotWrite(t *testing.T) {
	f := installedWithTimer(t)
	f.put(BackupTimerPath, operatorTimer, 0o644)
	f.commands = nil
	f.put("/root/answers.yaml", ciAnswers, 0o600)
	app, out := newApp(f, "")
	require.NoError(t, app.Install(context.Background(), InstallOptions{Answers: "/root/answers.yaml", Yes: true}), out.String())

	assert.Equal(t, operatorTimer, f.content(BackupTimerPath), "the operator's timer is untouched")
	assert.True(t, f.has(BackupUnitPath))
	assert.False(t, f.ran("systemctl disable --now dhow-backup.timer"))
	assert.Contains(t, out.String(), BackupTimerPath+" is not the file this installer writes")
}

func TestTurningTheTimerOffStillRemovesUnitsTheInstallerWrote(t *testing.T) {
	f := installedWithTimer(t)
	f.put("/root/answers.yaml", ciAnswers, 0o600)
	app, out := newApp(f, "")
	require.NoError(t, app.Install(context.Background(), InstallOptions{Answers: "/root/answers.yaml", Yes: true}), out.String())
	assert.False(t, f.has(BackupUnitPath))
	assert.False(t, f.has(BackupTimerPath))
	assert.NotContains(t, out.String(), "is not the file this installer writes")
}

func TestUninstallLeavesUnitsTheInstallerDidNotWrite(t *testing.T) {
	f := installedWithTimer(t)
	f.put(BackupUnitPath, "[Service]\nExecStart=/bin/true\n", 0o644)
	app, out := newApp(f, "")
	require.NoError(t, app.Uninstall(context.Background(), UninstallOptions{Yes: true}), out.String())
	assert.True(t, f.has(BackupUnitPath))
	assert.False(t, f.ran("systemctl disable --now dhow-backup.timer"))
	assert.Contains(t, out.String(), BackupUnitPath+" is not the file this installer writes")
}

func TestThePurgeWarningNamesTheBackupKeyAndTheBackupsThatNeedIt(t *testing.T) {
	f := installedWithTimer(t)
	app, out := newApp(f, PurgePhrase+"\n")
	require.NoError(t, app.Uninstall(context.Background(), UninstallOptions{Purge: true}), out.String())
	assert.Contains(t, out.String(), "It also deletes the backup key "+BackupKeyPath)
	assert.Contains(t, out.String(), "The backups in "+BackupDir+" stay on disk, but they cannot be opened without that key")
	assert.Contains(t, out.String(), "Copy the key somewhere safe")

	ar := NewMessages(LangAr).T(KeyPurgeBackupKey, BackupKeyPath, BackupDir)
	assert.Contains(t, ar, BackupKeyPath)
	assert.Contains(t, ar, BackupDir)
}

func TestDoctorChecksTheMajorVersionOfPgDump(t *testing.T) {
	f, _ := installedHost(t)
	d := doctorFor(f, Answers{Mode: ModeNative})
	finding := d.pgDump(context.Background())
	assert.Equal(t, SeverityOK, finding.Severity)
	assert.Contains(t, finding.Title, "18.1")

	f.stdout["pg_dump --version"] = "pg_dump (PostgreSQL) 16.4\n"
	finding = d.pgDump(context.Background())
	assert.Equal(t, SeverityWarn, finding.Severity)
	assert.True(t, finding.Advisory, "an old client warns and never makes doctor fail")
	assert.Contains(t, finding.Title, "16.4")
	assert.Contains(t, finding.Advice, "--pg-dump")

	f.stdout["pg_dump --version"] = "nothing useful\n"
	assert.Equal(t, SeverityWarn, d.pgDump(context.Background()).Severity)

	delete(f.bins, "pg_dump")
	finding = d.pgDump(context.Background())
	assert.Equal(t, SeverityWarn, finding.Severity)
	assert.Contains(t, finding.Title, "-")
}

func TestTheKeptUnitsNoteReadsInArabicToo(t *testing.T) {
	assert.Contains(t, NewMessages(LangAr).T(KeyNoteBackupUnitsKept, BackupTimerPath), BackupTimerPath)
}
