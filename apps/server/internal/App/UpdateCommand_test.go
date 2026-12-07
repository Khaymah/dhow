package app_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
)

func TestParseUpdateArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want app.UpdateOptions
		bad  bool
	}{
		{"apply", []string{"apply"}, app.UpdateOptions{Command: "apply"}, false},
		{"status", []string{"status"}, app.UpdateOptions{Command: "status"}, false},
		{"rollback", []string{"rollback"}, app.UpdateOptions{Command: "rollback"}, false},
		{"rollback with the confirmation", []string{"rollback", "--confirm", "1.0.0"}, app.UpdateOptions{Command: "rollback", Confirm: "1.0.0"}, false},
		{"recover at boot", []string{"recover", "--no-start"}, app.UpdateOptions{Command: "recover", NoStart: true}, false},
		{"recover by hand", []string{"recover", "--manual"}, app.UpdateOptions{Command: "recover", Manual: true}, false},
		{"nothing", nil, app.UpdateOptions{}, true},
		{"an unknown command", []string{"downgrade"}, app.UpdateOptions{}, true},
		{"a version in apply, which only reads the request", []string{"apply", "1.2.0"}, app.UpdateOptions{}, true},
		{"a flag that belongs to another command", []string{"apply", "--confirm", "1.0.0"}, app.UpdateOptions{}, true},
		{"an unknown flag", []string{"recover", "--force"}, app.UpdateOptions{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := app.ParseUpdateArgs(tt.args)
			if tt.bad {
				require.ErrorIs(t, err, app.ErrUpdateUsage)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTheUpdaterIsNotInTheServerImportGraph(t *testing.T) {
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on the PATH")
	}
	out, err := exec.CommandContext(t.Context(), goTool, "list", "-deps", "-f", "{{.ImportPath}}", ".").CombinedOutput()
	require.NoError(t, err, string(out))
	for _, pkg := range strings.Fields(string(out)) {
		assert.NotContains(t, pkg, "dhow/internal/updater", "the server mode must never reach the root helper")
	}
	assert.Contains(t, string(out), "dhow/internal/buildinfo", "the graph was not read")
}
