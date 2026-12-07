package e2e_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
)

const validHost = `{"Schema":1,"CheckedAt":"2026-12-04T10:00:00Z","UnitsOff":["dhow-update.timer"],"UnitDrift":false,"WrongPermissions":0,"UpdateAttention":false}`

func hostHelper(dir string) updates.FileHelper {
	return updates.FileHelper{Dir: dir, TrustedUID: uint32(os.Getuid())}
}

func TestHostFactsAreNotApplicableWithoutTheRequestFolder(t *testing.T) {
	_, state, err := hostHelper(filepath.Join(t.TempDir(), "missing")).Host()
	require.NoError(t, err)
	assert.Equal(t, updates.HostNotApplicable, state)
}

func TestHostFactsAreMissingBeforeTheHelperReports(t *testing.T) {
	_, state, err := hostHelper(t.TempDir()).Host()
	require.NoError(t, err)
	assert.Equal(t, updates.HostMissing, state)
}

func TestHostFactsAreReadFromTheFileTheHelperWrote(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, installer.HostFactsFile), []byte(validHost), 0o644))
	facts, state, err := hostHelper(dir).Host()
	require.NoError(t, err)
	assert.Equal(t, updates.HostReported, state)
	assert.Equal(t, []string{"dhow-update.timer"}, facts.UnitsOff)
}

func TestHostFactsFromAFileTheHelperDoesNotOwnOrThatIsNotValidAreRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, installer.HostFactsFile)
	require.NoError(t, os.WriteFile(path, []byte(validHost), 0o644))
	stranger := updates.FileHelper{Dir: dir, TrustedUID: uint32(os.Getuid()) + 1}
	_, state, err := stranger.Host()
	require.ErrorIs(t, err, updates.ErrHelperStatus)
	assert.Equal(t, updates.HostMissing, state)

	require.NoError(t, os.WriteFile(path, []byte(`{"Schema":1,"CheckedAt":"2026-12-04T10:00:00Z","UnitsOff":[],"Secret":"x"}`), 0o644))
	_, _, err = hostHelper(dir).Host()
	require.ErrorIs(t, err, installer.ErrHostFacts)

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "real"), []byte(validHost), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(dir, "real"), path))
	_, state, err = hostHelper(dir).Host()
	require.Error(t, err)
	assert.Equal(t, updates.HostMissing, state)

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.WriteFile(path, []byte(validHost), 0o666))
	require.NoError(t, os.Chmod(path, 0o666))
	_, _, err = hostHelper(dir).Host()
	require.ErrorIs(t, err, updates.ErrHelperStatus, "a file others can write is not the helper's")
}

func TestAHelperThatCannotReportIsNotApplicable(t *testing.T) {
	svc := &updates.Service{}
	_, state, err := svc.Host(context.Background())
	require.NoError(t, err)
	assert.Equal(t, updates.HostNotApplicable, state)
}
