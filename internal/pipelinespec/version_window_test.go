package pipelinespec

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVersionVerdict(t *testing.T) {
	tests := []struct {
		name                     string
		version, current, oldest int
		want                     string
	}{
		{"the current version", 2, 2, 1, ""},
		{"one version back still works with a warning", 1, 2, 1, CodeVersionDeprecated},
		{"two versions back is refused", 1, 3, 2, CodeVersionUnsupported},
		{"a newer version is refused", 3, 2, 1, CodeVersionUnsupported},
		{"zero is refused", 0, 2, 1, CodeVersionUnsupported},
		{"negative is refused", -1, 2, 1, CodeVersionUnsupported},
		{"today only version 1 exists", 1, 1, 1, ""},
		{"today version 2 is refused", 2, 1, 1, CodeVersionUnsupported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, VersionVerdict(tt.version, tt.current, tt.oldest))
		})
	}
}

func TestTheWindowIsTheCurrentVersionAndOneBack(t *testing.T) {
	assert.Equal(t, max(SupportedVersion-1, 1), OldestSupportedVersion)
}
