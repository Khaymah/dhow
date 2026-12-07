package e2e_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
)

func init() { groupKeys["updates"] = "Updates" }

func TestTheUpdateSettingsDefaultToCheckingAndNotifying(t *testing.T) {
	env := apptest.New(t)
	owner, _, _ := ownerWithTotp(t, env)
	v := readSettings(t, owner)
	assert.Equal(t, "on", v.field(t, "Updates", "Check").text(t))
	assert.Equal(t, "notify", v.field(t, "Updates", "Policy").text(t))
	assert.Equal(t, "", v.field(t, "Updates", "Window").text(t))
	assert.Equal(t, "stable", v.field(t, "Updates", "Channel").text(t))
}

func TestAStoredPolicyDoesNotChangeWhatTheServerDoes(t *testing.T) {
	env := apptest.New(t)
	owner, _, fresh := ownerWithTotp(t, env)
	v := save(t, owner, "updates", fresh(), map[string]any{"Policy": "all", "Window": "02:00-04:00", "Channel": "rc"})
	assert.Equal(t, "all", v.field(t, "Updates", "Policy").text(t))
	assert.Equal(t, "02:00-04:00", v.field(t, "Updates", "Window").text(t))
	res := owner.Get("/system/updates")
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	var s struct{ Policy, EffectivePolicy, Window, Channel string }
	res.Decode(t, &s)
	assert.Equal(t, "all", s.Policy)
	assert.Equal(t, "notify", s.EffectivePolicy, "in M10 every policy only notifies")
	assert.Equal(t, "rc", s.Channel)
}

func TestInvalidUpdateSettingsAreRefusedAndSecondFactorIsRequired(t *testing.T) {
	env := apptest.New(t)
	owner, d, fresh := ownerWithTotp(t, env)
	version := readSettings(t, owner).version("Updates")
	for name, fields := range map[string]map[string]any{
		"a window with equal ends": {"Window": "02:00-02:00"},
		"a window out of range":    {"Window": "25:00-26:00"},
	} {
		res := put(owner, "updates", version, fresh(), fields)
		assert.Equal(t, http.StatusBadRequest, res.Status, name)
		assert.Equal(t, "SETTING_INVALID", errorCode(res), name)
	}
	res := put(owner, "updates", version, apptest.PasswordFactor(d.Password), map[string]any{"Check": "off"})
	assert.NotEqual(t, http.StatusOK, res.Status, "a password is not enough once a second factor exists")
	assert.Equal(t, "on", readSettings(t, owner).field(t, "Updates", "Check").text(t))
}

func TestTheUpdateCheckFromTheEnvironmentIsLocked(t *testing.T) {
	env := apptest.NewWithOptions(t, apptest.Options{Profile: func(c *config.Config) { c.SetEnvSetting(settingspec.EnvUpdateCheck, "off") }})
	owner, _, fresh := ownerWithTotp(t, env)
	v := readSettings(t, owner)
	assert.True(t, v.field(t, "Updates", "Check").Locked)
	assert.Equal(t, "off", v.field(t, "Updates", "Check").text(t))
	res := put(owner, "updates", v.version("Updates"), fresh(), map[string]any{"Check": "on"})
	assert.Equal(t, http.StatusConflict, res.Status)
	assert.Equal(t, "SETTING_LOCKED_BY_ENV", errorCode(res))
}
