package workflows_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

type step struct {
	Name  string `yaml:"name"`
	Run   string `yaml:"run"`
	Shell string `yaml:"shell"`
}

type job struct {
	Steps    []step `yaml:"steps"`
	Defaults struct {
		Run struct {
			Shell string `yaml:"shell"`
		} `yaml:"run"`
	} `yaml:"defaults"`
}

type workflow struct {
	Defaults struct {
		Run struct {
			Shell string `yaml:"shell"`
		} `yaml:"run"`
	} `yaml:"defaults"`
	Jobs map[string]job `yaml:"jobs"`
}

func load(t *testing.T, name string) workflow {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", name))
	require.NoError(t, err)
	var parsed workflow
	require.NoError(t, yaml.Unmarshal(raw, &parsed))
	return parsed
}

func TestReleaseWorkflowsRunScriptsWithPipefail(t *testing.T) {
	for _, name := range []string{"release.yml", "release-gates.yml"} {
		parsed := load(t, name)
		assert.Equal(t, "bash", parsed.Defaults.Run.Shell, "%s must declare defaults.run.shell: bash so every run script gets -eo pipefail", name)
		for jobName, j := range parsed.Jobs {
			assert.Empty(t, j.Defaults.Run.Shell, "%s job %s must not override the shell", name, jobName)
			for _, s := range j.Steps {
				if s.Shell != "" {
					assert.Equal(t, "bash", s.Shell, "%s job %s step %q must keep bash", name, jobName, s.Name)
				}
			}
		}
	}
}

func TestNoGateOutputGoesThroughTee(t *testing.T) {
	parsed := load(t, "release-gates.yml")
	for jobName, j := range parsed.Jobs {
		for _, s := range j.Steps {
			for _, line := range strings.Split(s.Run, "\n") {
				if strings.Contains(line, "deploy/release/") {
					assert.NotContains(t, line, "|", "%s step %q must write the tool output to a file and fail on its own status", jobName, s.Name)
				}
			}
		}
	}
}
