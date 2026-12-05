package masking_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
)

func TestNodesWithManyEdgesFindEveryEdge(t *testing.T) {
	m := masking.New()
	const alphabet = "abcdefghijklmnopqrstuvwxyz"
	for i := range len(alphabet) {
		require.True(t, m.Add([]byte("common-prefix-"+string(alphabet[i])+"-tail")))
	}
	for i := range len(alphabet) {
		secretValue := "common-prefix-" + string(alphabet[i]) + "-tail"
		assert.Equal(t, "<***>", m.MaskString("<"+secretValue+">"), secretValue)
	}
}
