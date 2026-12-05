package app_test

import (
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	middleware "github.com/Khaymah/dhow/apps/server/internal/Core/Middleware"
)

type deprecatedSpecOperation struct {
	Deprecated   bool   `yaml:"deprecated"`
	Sunset       string `yaml:"x-dhow-sunset"`
	DeprecatedAt string `yaml:"x-dhow-deprecated-at"`
	ExternalDocs struct {
		URL string `yaml:"url"`
	} `yaml:"externalDocs"`
}

func specDeprecations(t *testing.T) []middleware.DeprecatedOperation {
	t.Helper()
	raw, err := os.ReadFile(openapiFile)
	require.NoError(t, err)
	var spec struct {
		Paths map[string]map[string]deprecatedSpecOperation `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &spec))
	var out []middleware.DeprecatedOperation
	for path, ops := range spec.Paths {
		for method, op := range ops {
			if !op.Deprecated {
				assert.Empty(t, op.Sunset, "%s %s has x-dhow-sunset but is not deprecated", method, path)
				continue
			}
			sunset, err := time.Parse(time.DateOnly, op.Sunset)
			require.NoError(t, err, "%s %s needs x-dhow-sunset as YYYY-MM-DD", method, path)
			since, err := time.Parse(time.DateOnly, op.DeprecatedAt)
			require.NoError(t, err, "%s %s needs x-dhow-deprecated-at as YYYY-MM-DD", method, path)
			assert.True(t, sunset.After(since), "%s %s: the sunset must come after the deprecation date", method, path)
			require.NotEmpty(t, op.ExternalDocs.URL, "%s %s needs externalDocs.url for the Link header", method, path)
			out = append(out, middleware.DeprecatedOperation{Method: strings.ToUpper(method), Path: path, DeprecatedAt: since, Sunset: sunset, Link: op.ExternalDocs.URL})
		}
	}
	return out
}

func sortOperations(ops []middleware.DeprecatedOperation) {
	sort.Slice(ops, func(i, j int) bool { return ops[i].Key() < ops[j].Key() })
}

func TestDeprecatedOperationsMatchTheOpenAPISpec(t *testing.T) {
	want := specDeprecations(t)
	got := app.DeprecatedOperations()
	sortOperations(want)
	sortOperations(got)
	assert.Equal(t, len(want), len(got), "every deprecated operation in openapi.yaml must be listed in App/Deprecations.go and the other way round")
	for i := range min(len(want), len(got)) {
		assert.Equal(t, want[i].Key(), got[i].Key())
		assert.True(t, want[i].Sunset.Equal(got[i].Sunset), want[i].Key())
		assert.True(t, want[i].DeprecatedAt.Equal(got[i].DeprecatedAt), want[i].Key())
		assert.Equal(t, want[i].Link, got[i].Link, want[i].Key())
	}
}

func TestEveryDeprecatedOperationIsARealRoute(t *testing.T) {
	routes := map[string]bool{}
	for _, rule := range app.Policies() {
		routes[rule.Key()] = true
	}
	for _, op := range app.DeprecatedOperations() {
		assert.True(t, routes[op.Key()], "%s is not a route", op.Key())
	}
}
