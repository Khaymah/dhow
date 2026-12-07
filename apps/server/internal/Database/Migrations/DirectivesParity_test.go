package migrations

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/directives"
)

func lastOf(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return items[len(items)-1]
}

func TestReleaseGateReadsTheSameDirectivesAsTheRuntime(t *testing.T) {
	var files []string
	for _, pattern := range []string{"testdata/compat/*.sql", "*.sql"} {
		found, err := filepath.Glob(pattern)
		require.NoError(t, err)
		files = append(files, found...)
	}
	require.NotEmpty(t, files)
	compared := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		runtime, err := ParseUp(string(raw))
		if err != nil {
			continue
		}
		gate, err := directives.Parse(string(raw))
		require.NoError(t, err, file)
		compared++
		assert.Equal(t, runtime.Phase, lastOf(gate.Phases), file)
		assert.Equal(t, runtime.Floor, lastOf(gate.Floors), file)
	}
	assert.Greater(t, compared, 50)
}
