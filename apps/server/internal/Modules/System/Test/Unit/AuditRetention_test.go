package unit_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	i18n "github.com/Khaymah/dhow/apps/server/internal/Core/I18n"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	system "github.com/Khaymah/dhow/apps/server/internal/Modules/System"
	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/System/Gen"
	support "github.com/Khaymah/dhow/apps/server/internal/Modules/System/Test/Support"
	"github.com/Khaymah/dhow/internal/installer/fakesys"
)

const auditRetentionCode = "auditRetention"

type fakeAudit struct {
	facts installer.AuditFacts
	known bool
}

func (f fakeAudit) AuditFacts(context.Context) (installer.AuditFacts, bool) { return f.facts, f.known }

func auditCheck(t *testing.T, lang i18n.Locale, reader system.AuditReader) (gen.DoctorCheck, bool) {
	t.Helper()
	clock := func() time.Time { return doctorNow }
	health := system.NewHealthService(support.FakeDB{}, support.FakeMigrations{}, support.DiscardLogger())
	controller := system.NewController(health, system.NewMetaService(support.FakeQueries{})).
		WithDoctor(system.NewDoctorService(health, doctorBuild, system.DoctorOptions{
			Host: fakesys.New(), StateDir: privateStateDir, Clock: fixedClock{at: doctorNow}, Now: clock, Audit: reader,
		}))
	data := doctorData(t, asUser(lang, ownerSubject()), controller)
	require.NotNil(t, data.Checks)
	for _, c := range *data.Checks {
		if c.Code == auditRetentionCode {
			return c, true
		}
	}
	return gen.DoctorCheck{}, false
}

func TestExpiredAuditEventsBeforeTheFirstPurgeAreAWarnThatStatesTheDays(t *testing.T) {
	for lang, m := range map[i18n.Locale]installer.Messages{i18n.En: installer.NewMessages(installer.LangEn), i18n.Ar: installer.NewMessages(installer.LangAr)} {
		t.Run(string(lang), func(t *testing.T) {
			check, found := auditCheck(t, lang, fakeAudit{facts: installer.AuditFacts{Days: 90, Expired: true}, known: true})
			require.True(t, found)
			assert.Equal(t, gen.DoctorStatusWarn, check.Status)
			assert.Equal(t, m.T(installer.KeyCheckAuditRetention, 90), check.Title)
			require.NotNil(t, check.Fix)
			assert.Equal(t, m.T(installer.KeyAdviceAuditRetention, 90), *check.Fix)
			assert.Contains(t, *check.Fix, "DHOW_AUDIT_RETENTION_DAYS")
			require.NotNil(t, check.DocsPath)
			assert.Contains(t, *check.DocsPath, "install/configuration.md#")
		})
	}
}

func TestTheAuditCheckNeverFailsAndStaysQuietWhenNothingWillBeDeleted(t *testing.T) {
	tests := []struct {
		name  string
		facts installer.AuditFacts
	}{
		{"nothing is old enough", installer.AuditFacts{Days: 365}},
		{"the first purge already ran", installer.AuditFacts{Days: 90, Expired: true, Pruned: true}},
		{"the first purge ran and nothing is old", installer.AuditFacts{Days: 90, Pruned: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check, found := auditCheck(t, i18n.En, fakeAudit{facts: tt.facts, known: true})
			require.True(t, found)
			assert.Equal(t, gen.DoctorStatusInfo, check.Status)
			assert.Nil(t, check.Fix)
			assert.Contains(t, check.Title, "days")
		})
	}
}

func TestTheAuditCheckIsAbsentWhenTheFactsCannotBeRead(t *testing.T) {
	_, found := auditCheck(t, i18n.En, fakeAudit{})
	assert.False(t, found)
	_, found = auditCheck(t, i18n.En, nil)
	assert.False(t, found)
}
