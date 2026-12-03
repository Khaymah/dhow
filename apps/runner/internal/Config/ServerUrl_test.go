package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	config "github.com/Khaymah/dhow/apps/runner/internal/Config"
)

func TestAServerAddressWithoutAHostIsRefused(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		dev  bool
	}{
		{"a port only", "https://:443", false},
		{"a non-default port only", "https://:8443", false},
		{"a development port only", "http://:8080", true},
		{"an empty bracketed host", "https://[]:443", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := config.ParseServerURL(tt.raw, tt.dev)
			assert.Nil(t, u)
			assert.Error(t, err)
		})
	}
}

func TestAServerOriginWithoutAHostIsRefused(t *testing.T) {
	e := base(t)
	e[config.EnvServerOrigin] = "https://:443"
	_, err := load(t, e, false, big8())
	assert.ErrorIs(t, err, config.ErrURLShape)
}
