package environments

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Environments/Models"
	"github.com/Khaymah/dhow/internal/jobspec"
)

func TestTheServerAndThePluginAcceptTheSameProjectNames(t *testing.T) {
	for name, want := range map[string]bool{
		"web":                   true,
		"web-2":                 true,
		"0web":                  true,
		strings.Repeat("a", 63): true,
		strings.Repeat("a", 64): false,
		"":                      false,
		"web_eu":                false,
		"_web":                  false,
		"-web":                  false,
		"Web":                   false,
		"web.eu":                false,
		"web eu":                false,
		"web/eu":                false,
		"web\n":                 false,
		"ويب":                   false,
	} {
		details := validateComposeSettings(&models.ComposeSettings{ProjectName: name, ComposeFile: "compose.yaml"})
		assert.Equal(t, want, len(details) == 0, "the server for %q", name)
		assert.Equal(t, want, jobspec.ValidComposeProject(name), "the plugin for %q", name)
	}
}
