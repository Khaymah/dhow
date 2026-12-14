package helprefs_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/helprefs"
)

const sample = `{
  "Type": "code",
  "Text": "sudo dhow-server backup create --out DIR\ndocker compose exec dhow dhow-server doctor\ndocker compose logs dhow | grep setup_url"
},
{
  "Type": "code",
  "Text": "dhow lint"
},
{
  "Type": "text",
  "Text": "run dhow-server frobnicate and set DHOW_REAL, DHOW_MISSING_ONE."
}`

var trees = map[string]helprefs.Tree{
	helprefs.BinaryServer: {"backup": {"create", "list"}, "doctor": nil},
	helprefs.BinaryCLI:    {"lint": nil},
}

func TestCommandsComeOnlyFromCodeAndSkipTheServiceNameInComposeCommands(t *testing.T) {
	got, err := helprefs.Commands(sample)
	require.NoError(t, err)
	assert.Equal(t, []helprefs.Command{
		{Binary: helprefs.BinaryServer, Words: []string{"backup", "create"}},
		{Binary: helprefs.BinaryServer, Words: []string{"doctor"}},
		{Binary: helprefs.BinaryCLI, Words: []string{"lint"}},
	}, got)
}

func TestACommandThatDoesNotExistIsNamedAndOneThatExistsIsNot(t *testing.T) {
	bad := helprefs.Unknown([]helprefs.Command{
		{Binary: helprefs.BinaryServer, Words: []string{"backup", "create"}},
		{Binary: helprefs.BinaryServer, Words: []string{"backup", "wipe"}},
		{Binary: helprefs.BinaryServer, Words: []string{"frobnicate"}},
		{Binary: helprefs.BinaryServer},
		{Binary: helprefs.BinaryCLI, Words: []string{"lint", "somefile"}},
		{Binary: helprefs.BinaryCLI, Words: []string{"deploy"}},
	}, trees)
	assert.Equal(t, []string{"dhow deploy", "dhow-server backup wipe", "dhow-server frobnicate"}, bad)
}

func TestAnEnvironmentVariableNobodyDeclaresIsNamed(t *testing.T) {
	assert.Equal(t, []string{"DHOW_MISSING_ONE"}, helprefs.UnknownEnv(sample, []string{"DHOW_REAL"}))
}

func TestACommandOfABinaryWithoutATreeIsLeftToTheTestThatOwnsIt(t *testing.T) {
	only := map[string]helprefs.Tree{helprefs.BinaryCLI: trees[helprefs.BinaryCLI]}
	assert.Empty(t, helprefs.Unknown([]helprefs.Command{{Binary: helprefs.BinaryServer, Words: []string{"frobnicate"}}}, only))
}
