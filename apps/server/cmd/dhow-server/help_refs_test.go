package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	"github.com/Khaymah/dhow/internal/helprefs"
)

var generatedHelp = []string{
	filepath.Join("..", "..", "..", "web", "Src", "Core", "Help", "Generated", "HelpContentAr.ts"),
	filepath.Join("..", "..", "..", "web", "Src", "Core", "Help", "Generated", "HelpContentEn.ts"),
}

func serverCommandTree() helprefs.Tree {
	return helprefs.Tree{
		commandHealthcheck:         nil,
		commandVersion:             nil,
		app.CommandMigrate:         {app.MigrateStatus, app.MigratePlan, app.MigrateDryRun},
		app.CommandKeys:            {app.KeysInit, app.KeysStatus, app.KeysGenerate, app.KeysActivate, app.KeysExport, app.KeysRekey},
		commandBackup:              {backupCreate, backupList, backupVerify, backupRestore},
		app.CommandUpdate:          {app.UpdateApply, app.UpdateStatus, app.UpdateGate, app.UpdateRollback, app.UpdateRecover},
		installer.CommandInstall:   nil,
		installer.CommandDoctor:    nil,
		installer.CommandUninstall: nil,
	}
}

func TestEveryServerCommandTheHelpNamesExists(t *testing.T) {
	trees := map[string]helprefs.Tree{helprefs.BinaryServer: serverCommandTree()}
	seen := 0
	for _, path := range generatedHelp {
		content, err := helprefs.Read(path)
		require.NoError(t, err)
		commands, err := helprefs.Commands(content)
		require.NoError(t, err)
		for _, c := range commands {
			if c.Binary == helprefs.BinaryServer {
				seen++
			}
		}
		assert.Empty(t, helprefs.Unknown(commands, trees), "%s names a dhow-server command that the server does not have", path)
	}
	assert.Positive(t, seen, "the help content names no dhow-server command, so the check reads nothing")
}
