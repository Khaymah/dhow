package installer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var hostNow = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func enabledUnits(f *fakeSys, names ...string) {
	for _, n := range names {
		f.ok["systemctl is-enabled --quiet "+n] = true
	}
}

func healthyHost(f *fakeSys) {
	f.put(UnitPath, string(UnitFile), 0o644)
	enabledUnits(f, "dhow-update.path", "dhow-update.timer", "dhow-update-recover.service")
}

func TestBackupAgeFindingThresholds(t *testing.T) {
	m := NewMessages(LangEn)
	tests := []struct {
		name   string
		newest time.Time
		want   Severity
		title  string
	}{
		{"never", time.Time{}, SeverityInfo, "No backup has been taken yet"},
		{"fresh", hostNow.Add(-3 * time.Hour), SeverityOK, "The last backup is 3 hours old"},
		{"a missed run is not yet one whole day late", hostNow.Add(-47 * time.Hour), SeverityOK, "The last backup is 47 hours old"},
		{"one daily run missed", hostNow.Add(-48 * time.Hour), SeverityWarn, "The last backup is 48 hours old"},
		{"a week", hostNow.Add(-170 * time.Hour), SeverityWarn, "The last backup is 170 hours old"},
		{"a stamp within the slack counts as new", hostNow.Add(2 * time.Minute), SeverityOK, "The last backup is 0 hours old"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BackupAgeFinding(m, tt.newest, hostNow)
			assert.Equal(t, tt.want, got.Severity)
			assert.Equal(t, tt.title, got.Title)
			if tt.want == SeverityWarn || tt.want == SeverityInfo {
				assert.Contains(t, got.Advice, "dhow-server backup create")
			}
		})
	}
}

func TestCollectHostFactsReadsTheNewestBackupOfBothFolders(t *testing.T) {
	f := newFake()
	healthyHost(f)
	f.put(BackupDir+"/dhow-backup-1.4.0-20261201T030000Z.dhowbak", "x", 0o600)
	f.put(BackupDir+"/dhow-backup-1.4.0-20261202T030000Z.dhowbak", "x", 0o600)
	f.put(BackupDir+"/pre-update/dhow-backup-1.4.0-20261203T101500Z.dhowbak", "x", 0o600)
	f.put(BackupDir+"/dhow-backup-1.4.0-20261230T030000Z.part", "x", 0o600)
	f.put(BackupDir+"/notes-20261231T000000Z.dhowbak", "x", 0o600)
	facts := CollectHostFacts(context.Background(), f, hostNow)
	assert.Equal(t, time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC), facts.BackupNewestAt)
	assert.Equal(t, hostNow, facts.CheckedAt)
	assert.Empty(t, facts.UnitsOff)
	assert.False(t, facts.UnitDrift)
	assert.Zero(t, facts.WrongPermissions)
	assert.False(t, facts.UpdateAttention)
}

func TestABackupNameFromTheFutureIsIgnored(t *testing.T) {
	f := newFake()
	healthyHost(f)
	f.put(BackupDir+"/dhow-backup-1.4.0-20261203T101500Z.dhowbak", "x", 0o600)
	f.put(BackupDir+"/dhow-backup-1.4.0-20261204T121000Z.dhowbak", "x", 0o600)
	f.put(BackupDir+"/dhow-backup-1.4.0-20301231T030000Z.dhowbak", "x", 0o600)
	facts := CollectHostFacts(context.Background(), f, hostNow)
	assert.Equal(t, time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC), facts.BackupNewestAt)
	only := newFake()
	healthyHost(only)
	only.put(BackupDir+"/dhow-backup-1.4.0-20301231T030000Z.dhowbak", "x", 0o600)
	assert.True(t, CollectHostFacts(context.Background(), only, hostNow).BackupNewestAt.IsZero())
}

func TestCollectHostFactsFindsTheProblems(t *testing.T) {
	f := newFake()
	f.put(UnitPath, "changed", 0o644)
	f.put(SecretKeyPath, "k", 0o644)
	f.put(BackupTimerPath, string(BackupTimerFile), 0o644)
	f.put(UpdateRequestDir+"/status.json", `{"Result":"NEEDS_ATTENTION"}`, 0o644)
	enabledUnits(f, "dhow-update.timer")
	facts := CollectHostFacts(context.Background(), f, hostNow)
	assert.Equal(t, []string{"dhow-update.path", "dhow-update-recover.service", "dhow-backup.timer"}, facts.UnitsOff)
	assert.True(t, facts.UnitDrift)
	assert.Equal(t, 1, facts.WrongPermissions)
	assert.False(t, facts.UpdateAttention, "a system that cannot read without following links reads nothing from the helper folder")
	assert.True(t, facts.BackupNewestAt.IsZero())
}

func TestTheBackupTimerIsOnlyCheckedWhenItsFileExists(t *testing.T) {
	f := newFake()
	healthyHost(f)
	assert.Empty(t, CollectHostFacts(context.Background(), f, hostNow).UnitsOff)
}

func codes(findings []CodedFinding) map[string]Severity {
	out := map[string]Severity{}
	for _, c := range findings {
		out[c.Code] = c.Finding.Severity
	}
	return out
}

func TestHostFindingsGiveAReasonAndOneFixForEveryProblem(t *testing.T) {
	m := NewMessages(LangEn)
	bad := HostFacts{
		BackupNewestAt: hostNow.Add(-72 * time.Hour), UnitsOff: []string{"dhow-update.timer"}, UnitDrift: true, WrongPermissions: 2, UpdateAttention: true,
	}
	got := HostFindings(m, bad, hostNow)
	assert.Equal(t, map[string]Severity{
		CheckBackupAge: SeverityWarn, CheckUpdateUnits: SeverityWarn, CheckUpdateAttention: SeverityFail, CheckHostUnit: SeverityWarn, CheckHostPermissions: SeverityFail,
	}, codes(got))
	for _, c := range got {
		assert.NotEmpty(t, c.Finding.Title, c.Code)
		assert.NotEmpty(t, c.Finding.Advice, c.Code)
	}
	assert.Equal(t, "These systemd units are not enabled: dhow-update.timer", got[1].Finding.Title)
	for _, c := range HostFindings(m, HostFacts{BackupNewestAt: hostNow}, hostNow) {
		assert.Equal(t, SeverityOK, c.Finding.Severity, c.Code)
	}
}

func TestHostReportFindingWarnsWhenTheHelperIsSilent(t *testing.T) {
	m := NewMessages(LangAr)
	fresh := HostFacts{CheckedAt: hostNow.Add(-HostFactsMaxAge)}
	assert.Equal(t, SeverityOK, HostReportFinding(m, fresh, true, hostNow).Severity)
	stale := HostFacts{CheckedAt: hostNow.Add(-HostFactsMaxAge - time.Second)}
	got := HostReportFinding(m, stale, true, hostNow)
	assert.Equal(t, SeverityWarn, got.Severity)
	assert.Contains(t, got.Advice, "dhow-update.timer")
	assert.Equal(t, SeverityWarn, HostReportFinding(m, HostFacts{}, false, hostNow).Severity)
}

func TestParseHostFactsIsStrict(t *testing.T) {
	facts := CollectHostFacts(context.Background(), newFake(), hostNow)
	good, err := json.Marshal(facts)
	require.NoError(t, err)
	parsed, err := ParseHostFacts(good)
	require.NoError(t, err)
	assert.Equal(t, facts, parsed)
	tests := map[string]string{
		"unknown field":   `{"Schema":1,"CheckedAt":"2026-12-04T12:00:00Z","UnitsOff":[],"Path":"/etc"}`,
		"wrong schema":    `{"Schema":2,"CheckedAt":"2026-12-04T12:00:00Z","UnitsOff":[]}`,
		"no time":         `{"Schema":1,"UnitsOff":[]}`,
		"bad unit name":   `{"Schema":1,"CheckedAt":"2026-12-04T12:00:00Z","UnitsOff":["../x"]}`,
		"negative count":  `{"Schema":1,"CheckedAt":"2026-12-04T12:00:00Z","UnitsOff":[],"WrongPermissions":-1}`,
		"trailing data":   string(good) + `{}`,
		"not json":        `nope`,
		"too many units":  `{"Schema":1,"CheckedAt":"2026-12-04T12:00:00Z","UnitsOff":["a.timer","a.timer","a.timer","a.timer","a.timer","a.timer","a.timer","a.timer","a.timer"]}`,
		"too large input": string(make([]byte, maxHostFactsBytes+1)),
	}
	for name, doc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseHostFacts([]byte(doc))
			require.ErrorIs(t, err, ErrHostFacts)
		})
	}
}

func TestDoctorCommandPrintsTheSameSentencesAsTheServerChecks(t *testing.T) {
	f := newFake()
	healthyHost(f)
	f.put(BackupDir+"/dhow-backup-1.4.0-20261130T030000Z.dhowbak", "x", 0o600)
	f.clock = hostNow
	m := NewMessages(LangEn)
	d := doctorFor(f, Answers{Mode: ModeNative})
	var cli []string
	for _, finding := range d.hostFindings(context.Background()) {
		cli = append(cli, finding.Title)
	}
	checks := ServerChecks(context.Background(), ServerInputs{Host: &HostReport{Facts: CollectHostFacts(context.Background(), f, hostNow), Found: true}, Now: func() time.Time { return hostNow }}, m)
	var server []string
	for _, c := range checks {
		if c.Code == CheckBackupAge || c.Code == CheckUpdateUnits {
			server = append(server, c.Title)
		}
	}
	assert.Equal(t, cli, server)
	assert.Equal(t, "The last backup is 105 hours old", cli[0])
}

func TestServerChecksHideTheStaleHostChecks(t *testing.T) {
	m := NewMessages(LangEn)
	now := func() time.Time { return hostNow }
	stale := HostFacts{CheckedAt: hostNow.Add(-4 * time.Hour), UpdateAttention: true}
	got := ServerChecks(context.Background(), ServerInputs{Host: &HostReport{Facts: stale, Found: true}, Now: now}, m)
	require.Len(t, got, 1)
	assert.Equal(t, CheckUpdateHelper, got[0].Code)
	assert.Equal(t, SeverityWarn, got[0].Severity)
	missing := ServerChecks(context.Background(), ServerInputs{Host: &HostReport{}, Now: now}, m)
	require.Len(t, missing, 1)
	assert.NotEmpty(t, missing[0].Fix)
	assert.Empty(t, ServerChecks(context.Background(), ServerInputs{Now: now}, m))
}

func TestServerChecksListTheSourceOfEverySetting(t *testing.T) {
	m := NewMessages(LangEn)
	in := ServerInputs{Sources: &SettingSources{Values: map[string]string{"DHOW_SMTP_HOST": SourceEnv}, Providers: 2, ProvidersFrom: SourceDatabase}}
	got := ServerChecks(context.Background(), in, m)
	require.Greater(t, len(got), 2)
	titles := map[string]string{}
	for _, c := range got {
		titles[c.Code] = c.Title
		assert.Equal(t, SeverityInfo, c.Severity, c.Code)
		assert.Empty(t, c.Fix, c.Code)
	}
	assert.Equal(t, "DHOW_SMTP_HOST comes from the environment (locked in the dashboard)", titles["setting.DHOW_SMTP_HOST"])
	assert.Equal(t, "Sign-in providers: 2, from the database (set in the dashboard)", titles[CheckProviders])
	assert.Contains(t, titles["setting.DHOW_SMTP_PORT"], "the database or the default (the database could not be read from here)")
}

func attention(t *testing.T, path string, owner int) bool {
	t.Helper()
	return updateNeedsAttention(NewHost(), path, owner)
}

func TestTheStatusFileIsReadOnlyWhenItIsAPlainSmallFileOfTheRightOwner(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "status.json")
	me := os.Getuid()
	require.NoError(t, os.WriteFile(path, []byte(`{"Result":"NEEDS_ATTENTION"}`), 0o644))
	assert.True(t, attention(t, path, me))
	assert.False(t, attention(t, path, me+1), "a file of another owner is ignored")
	require.NoError(t, os.WriteFile(path, []byte(`{"Result":"ok"}`), 0o644))
	assert.False(t, attention(t, path, me))
	assert.False(t, attention(t, filepath.Join(dir, "missing.json"), me))

	big := filepath.Join(dir, "big.json")
	require.NoError(t, os.WriteFile(big, append([]byte(`{"Result":"NEEDS_ATTENTION","Pad":"`), make([]byte, maxStatusFileBytes)...), 0o644))
	assert.False(t, attention(t, big, me), "an oversize file is refused")

	target := filepath.Join(dir, "real.json")
	require.NoError(t, os.WriteFile(target, []byte(`{"Result":"NEEDS_ATTENTION"}`), 0o644))
	link := filepath.Join(dir, "link.json")
	require.NoError(t, os.Symlink(target, link))
	assert.False(t, attention(t, link, me), "a symlink is refused")
	zero := filepath.Join(dir, "zero.json")
	require.NoError(t, os.Symlink("/dev/zero", zero))
	assert.False(t, attention(t, zero, me))
}

func TestAFifoInPlaceOfTheStatusFileDoesNotHangTheHelper(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	require.NoError(t, syscall.Mkfifo(path, 0o644))
	done := make(chan bool, 1)
	go func() { done <- attention(t, path, os.Getuid()) }()
	select {
	case got := <-done:
		assert.False(t, got)
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO blocked")
	}
}
