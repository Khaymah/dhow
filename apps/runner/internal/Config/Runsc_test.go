package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
)

func TestSettingTheRunscPathStopsStartup(t *testing.T) {
	e := base(t)
	e[config.EnvRunscPath] = "/usr/bin/true"
	_, err := load(t, e, false, big8())
	assert.ErrorIs(t, err, config.ErrGVisorUnsupported)
}
