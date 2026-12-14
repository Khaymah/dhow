package config_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/helprefs"
)

func TestEveryEnvironmentVariableTheHelpNamesIsDeclaredInTheConfig(t *testing.T) {
	declared := declaredEnvVars(t)
	named := 0
	for _, name := range []string{"HelpContentAr.ts", "HelpContentEn.ts"} {
		path := filepath.Join("..", "..", "..", "web", "Src", "Core", "Help", "Generated", name)
		content, err := helprefs.Read(path)
		require.NoError(t, err)
		named += len(helprefs.EnvNames(content))
		assert.Empty(t, helprefs.UnknownEnv(content, declared), "%s names an environment variable that the server does not read", path)
	}
	assert.Positive(t, named, "the help content names no DHOW_ variable, so the check reads nothing")
}
