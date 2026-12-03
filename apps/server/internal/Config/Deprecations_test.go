package config_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func envOf(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestApplyDeprecations(t *testing.T) {
	rule := config.Deprecation{Old: "DHOW_OLD_NAME", New: "DHOW_NEW_NAME", Since: "0.2.0", RemovedIn: "0.4.0"}
	tests := []struct {
		name       string
		env        map[string]string
		current    string
		wantNew    string
		wantNotice int
		wantErr    error
		wantText   []string
	}{
		{"neither set", map[string]string{}, "0.2.0", "", 0, nil, nil},
		{"new only", map[string]string{"DHOW_NEW_NAME": "b"}, "0.2.0", "b", 0, nil, nil},
		{"old only works with a notice", map[string]string{"DHOW_OLD_NAME": "a"}, "0.3.0", "a", 1, nil, nil},
		{"both with the same value is a notice", map[string]string{"DHOW_OLD_NAME": "a", "DHOW_NEW_NAME": "a"}, "0.3.0", "a", 1, nil, nil},
		{"both with different values stops", map[string]string{"DHOW_OLD_NAME": "a", "DHOW_NEW_NAME": "b"}, "0.3.0", "", 0, config.ErrDeprecatedConflict, []string{"DHOW_OLD_NAME", "DHOW_NEW_NAME"}},
		{"old after the removal stops and names the new one", map[string]string{"DHOW_OLD_NAME": "a"}, "v0.4.0", "", 0, config.ErrDeprecatedRemoved, []string{"DHOW_NEW_NAME"}},
		{"old after the removal stops even when both agree", map[string]string{"DHOW_OLD_NAME": "a", "DHOW_NEW_NAME": "a"}, "1.0.0", "", 0, config.ErrDeprecatedRemoved, []string{"DHOW_NEW_NAME"}},
		{"a development build never counts as removed", map[string]string{"DHOW_OLD_NAME": "a"}, "dev", "a", 1, nil, nil},
		{"a pre-release of the removal version counts as removed", map[string]string{"DHOW_OLD_NAME": "a"}, "0.4.0-rc.1", "", 0, config.ErrDeprecatedRemoved, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv, notices, err := config.ApplyDeprecations([]config.Deprecation{rule}, tt.current, envOf(tt.env))
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				for _, text := range tt.wantText {
					assert.ErrorContains(t, err, text)
				}
				return
			}
			require.NoError(t, err)
			assert.Len(t, notices, tt.wantNotice)
			assert.Equal(t, tt.wantNew, getenv("DHOW_NEW_NAME"))
		})
	}
}

func TestApplyDeprecationsLeavesOtherNamesAlone(t *testing.T) {
	getenv, _, err := config.ApplyDeprecations([]config.Deprecation{{Old: "A_OLD", New: "A_NEW"}}, "0.1.0", envOf(map[string]string{"A_OLD": "x", "OTHER": "y"}))
	require.NoError(t, err)
	assert.Equal(t, "y", getenv("OTHER"))
	assert.Equal(t, "x", getenv("A_NEW"))
}

func TestLoadWithoutRenamedNamesHasNoNotices(t *testing.T) {
	cfg, err := config.Load(env(valid()))
	require.NoError(t, err)
	assert.Empty(t, cfg.Deprecations)
}

func TestEveryRenamedVariableIsInTheChangedTableOfBothDocs(t *testing.T) {
	for _, path := range []string{"../../../../docs/install/configuration.md", "../../../../docs/en/install/configuration.md"} {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		for _, rule := range config.DeprecatedEnv() {
			assert.Contains(t, string(raw), "`"+rule.Old+"`", path)
			assert.Contains(t, string(raw), "`"+rule.New+"`", path)
		}
	}
}

func TestRenameRulesAreWellFormed(t *testing.T) {
	for _, rule := range config.DeprecatedEnv() {
		assert.NotEqual(t, rule.Old, rule.New)
		assert.NotEmpty(t, rule.Since, rule.Old)
	}
}
