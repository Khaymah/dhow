package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	app "github.com/Khaymah/dhow/apps/cli/internal/App"
	"github.com/Khaymah/dhow/internal/helprefs"
)

var generatedHelp = []string{
	filepath.Join("..", "..", "..", "web", "Src", "Core", "Help", "Generated", "HelpContentAr.ts"),
	filepath.Join("..", "..", "..", "web", "Src", "Core", "Help", "Generated", "HelpContentEn.ts"),
}

func cliCommandTree() helprefs.Tree {
	return helprefs.Tree{
		app.CommandLint:     nil,
		app.CommandMigrate:  nil,
		app.CommandVersion:  nil,
		app.CommandHelp:     nil,
		app.CommandArtifact: {app.SubcommandPush},
	}
}

func TestEveryCommandLineToolCommandTheHelpNamesExists(t *testing.T) {
	trees := map[string]helprefs.Tree{helprefs.BinaryCLI: cliCommandTree()}
	seen := 0
	for _, path := range generatedHelp {
		content, err := helprefs.Read(path)
		require.NoError(t, err)
		commands, err := helprefs.Commands(content)
		require.NoError(t, err)
		for _, c := range commands {
			if c.Binary == helprefs.BinaryCLI {
				seen++
			}
		}
		assert.Empty(t, helprefs.Unknown(commands, trees), "%s names a dhow command that the command line tool does not have", path)
	}
	assert.Positive(t, seen, "the help content names no dhow command, so the check reads nothing")
}
