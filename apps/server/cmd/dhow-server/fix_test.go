package main

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	i18n "github.com/Khaymah/dhow/apps/server/internal/Core/I18n"
	"github.com/Khaymah/dhow/internal/backup"
)

func TestTheBackupCodesAreTheSameInTheFormatAndInTheErrorCatalog(t *testing.T) {
	pairs := map[string]string{
		backup.CodeNotBackup: apperrors.CodeBackupNotABackup, backup.CodeUnsupportedFormat: apperrors.CodeBackupFormatUnsupported,
		backup.CodeWrongKey: apperrors.CodeBackupWrongKey, backup.CodeCorrupt: apperrors.CodeBackupCorrupt,
		backup.CodeTruncated: apperrors.CodeBackupTruncated, backup.CodeChunkMissing: apperrors.CodeBackupChunkMissing,
		backup.CodeChunkOrder: apperrors.CodeBackupChunkOrder, backup.CodeTrailingData: apperrors.CodeBackupTrailingData,
		backup.CodeManifest: apperrors.CodeBackupManifestInvalid, backup.CodePartMismatch: apperrors.CodeBackupPartMismatch,
		backup.CodeKeyFile: apperrors.CodeBackupKeyFileInvalid,
	}
	assert.Len(t, pairs, len(backupExitCodes), "every exit code of the format has a catalog entry")
	for fromFormat, fromCatalog := range pairs {
		assert.Equal(t, fromFormat, fromCatalog)
		_, ok := backupExitCodes[fromFormat]
		assert.True(t, ok, fromFormat)
	}
}

func TestEveryCommandErrorCarriesAFixAndAPageInBothLanguages(t *testing.T) {
	var names []string
	for _, rule := range exitRules {
		names = append(names, rule.name)
	}
	for name := range backupExitCodes {
		names = append(names, name)
	}
	require.Greater(t, len(names), 20)
	for _, name := range names {
		for _, l := range []i18n.Locale{i18n.Ar, i18n.En} {
			assert.NotEmpty(t, i18n.Fix(l, name), "%s %s has no fix", l, name)
			assert.NotEmpty(t, i18n.DocsPath(l, name), "%s %s has no page", l, name)
		}
	}
}

func TestEveryExitRuleMapsItsErrorToItsOwnCode(t *testing.T) {
	seen := map[int]string{}
	for _, rule := range exitRules {
		for _, m := range rule.match {
			err := asBackupError(fmt.Errorf("wrapped: %w", m))
			var be *backupError
			require.ErrorAs(t, err, &be, rule.name)
			assert.Equal(t, rule.code, be.ExitCode())
			assert.Equal(t, rule.name, be.Name())
		}
		if other, dup := seen[rule.code]; dup {
			assert.Equal(t, other, rule.name, "exit code %d is shared by different names", rule.code)
		}
		seen[rule.code] = rule.name
	}
	err := asBackupError(backup.ErrWrongKey)
	var be *backupError
	require.ErrorAs(t, err, &be)
	assert.Equal(t, 82, be.ExitCode())
	assert.Equal(t, apperrors.CodeBackupWrongKey, be.Name())
	assert.NoError(t, asBackupError(nil))
	plain := errors.New("not a backup error")
	assert.Equal(t, plain, asBackupError(plain))
}

func TestTheRestoreFixSentencesOfferForceOnlyToWhoMeansToReplace(t *testing.T) {
	for _, name := range []string{apperrors.CodeBackupRestoreRefused, apperrors.CodeBackupConfigWriteFailed} {
		assert.Contains(t, i18n.Fix(i18n.En, name), "only if you mean to replace what is there", name)
		assert.Contains(t, i18n.Fix(i18n.Ar, name), "فقط إذا كنت تقصد استبدال ما هو موجود", name)
	}
	refused := i18n.Fix(i18n.En, apperrors.CodeBackupRestoreRefused)
	assert.Contains(t, refused, "config destination that is not allowed")
	assert.Contains(t, i18n.Fix(i18n.Ar, apperrors.CodeBackupRestoreRefused), "وجهة إعدادات غير مسموحة")
}

func TestPrintFixSpeaksTheLanguageOfTheTerminal(t *testing.T) {
	err := asBackupError(backup.ErrWrongKey)
	var en bytes.Buffer
	printFix(&en, err, "en_US.UTF-8")
	assert.Contains(t, en.String(), "What to do: Use the key file that was in place")
	assert.Contains(t, en.String(), "More: https://github.com/Khaymah/dhow/blob/main/docs/en/install/backup.md#the-key-and-the-keyring")

	var ar bytes.Buffer
	printFix(&ar, err, "ar_EG.UTF-8")
	assert.Contains(t, ar.String(), "ماذا تفعل: استخدم ملف المفتاح")
	assert.Contains(t, ar.String(), "https://github.com/Khaymah/dhow/blob/main/docs/install/backup.md#المفتاح-وسلسلة-المفاتيح")

	var oldTerminal bytes.Buffer
	printFix(&oldTerminal, err, "ar_EG.ISO-8859-6")
	assert.Contains(t, oldTerminal.String(), "What to do:", "a terminal that cannot show Arabic gets English")

	var none bytes.Buffer
	printFix(&none, errors.New("plain"), "en")
	assert.Empty(t, none.String())
}
