package app_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/System/Gen"
	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
)

func hostDoctorChecks(t *testing.T, facts, lang string) map[string]gen.DoctorCheck {
	t.Helper()
	dir := t.TempDir()
	if facts != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, installer.HostFactsFile), []byte(facts), 0o644))
	}
	env := apptest.NewWithOptions(t, apptest.Options{UpdateHelper: updates.FileHelper{Dir: dir, TrustedUID: uint32(os.Getuid())}})
	owner, _ := env.SetupAndLogin()
	res := owner.Do(apptest.Request{Method: http.MethodGet, Path: doctorPath, Headers: map[string]string{"Accept-Language": lang}})
	report := doctorOf(t, res)
	require.NotNil(t, report.Checks)
	out := map[string]gen.DoctorCheck{}
	for _, c := range *report.Checks {
		out[c.Code] = c
	}
	return out
}

func TestDoctorShowsTheHostChecksTheHelperWroteWithAFixAndADocsPage(t *testing.T) {
	facts := `{"Schema":1,"CheckedAt":"` + time.Now().UTC().Format(time.RFC3339) + `","UnitsOff":["dhow-update.timer"],"UnitDrift":false,"WrongPermissions":1,"UpdateAttention":true}`
	checks := hostDoctorChecks(t, facts, "en")
	want := map[string]gen.DoctorStatus{
		installer.CheckUpdateHelper: "ok", installer.CheckUpdateUnits: "warn", installer.CheckUpdateAttention: "fail",
		installer.CheckHostPermissions: "fail", installer.CheckHostUnit: "ok", installer.CheckBackupAge: "info",
	}
	for code, status := range want {
		require.Contains(t, checks, code)
		assert.Equal(t, status, checks[code].Status, code)
		if status == "warn" || status == "fail" {
			require.NotNil(t, checks[code].Fix, code)
			require.NotNil(t, checks[code].DocsPath, code)
			assert.NotEmpty(t, *checks[code].DocsPath)
			continue
		}
		assert.Nil(t, checks[code].DocsPath, code)
	}
	assert.Equal(t, "install/upgrades.md#upgrading-with-the-update-button", *checks[installer.CheckUpdateAttention].DocsPath)
	ar := hostDoctorChecks(t, facts, "ar")
	assert.Equal(t, "install/upgrades.md#الترقية-بزر-التحديث", *ar[installer.CheckUpdateAttention].DocsPath)
	assert.NotEqual(t, checks[installer.CheckUpdateUnits].Title, ar[installer.CheckUpdateUnits].Title)
}

func TestDoctorWarnsWhenTheHelperHasNotReportedAndHidesTheOldHostChecks(t *testing.T) {
	checks := hostDoctorChecks(t, "", "en")
	require.Contains(t, checks, installer.CheckUpdateHelper)
	assert.Equal(t, gen.DoctorStatus("warn"), checks[installer.CheckUpdateHelper].Status)
	assert.NotContains(t, checks, installer.CheckBackupAge)
	assert.NotContains(t, checks, installer.CheckHostPermissions)
}

func TestDoctorListsTheSourceOfEverySettingWithoutItsValue(t *testing.T) {
	checks := hostDoctorChecks(t, "", "en")
	code := installer.CheckSettingPrefix + "DHOW_SMTP_HOST"
	require.Contains(t, checks, code)
	assert.Equal(t, gen.DoctorStatus("info"), checks[code].Status)
	assert.Contains(t, checks[code].Title, "the default")
	assert.Contains(t, checks, installer.CheckProviders)
}
