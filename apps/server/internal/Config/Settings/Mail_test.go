package settingspec_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
)

func TestTheSMTPHostRefusesControlCharacters(t *testing.T) {
	tests := []struct {
		name string
		host string
	}{
		{"a NUL byte", "\x00"},
		{"a NUL byte after a metadata address", "169.254.169.254\x00"},
		{"a NUL byte inside a name", "smtp\x00.example.com"},
		{"a bell", "smtp\x07.example.com"},
		{"a delete", "smtp.example.com\x7f"},
		{"a vertical tab", "smtp\x0b.example.com"},
		{"a next-line character", "smtp\u0085.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotNil(t, settingspec.ValidateValue(settingspec.EnvSMTPHost, tt.host))
		})
	}
}

func TestTheSMTPHostKeepsNamesAndAddressesAndArabicLabels(t *testing.T) {
	for _, host := range []string{"smtp.example.com", "127.0.0.1", "10.0.0.25", "بريد.example"} {
		assert.Nil(t, settingspec.ValidateValue(settingspec.EnvSMTPHost, host), host)
	}
}
