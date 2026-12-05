package stack_test

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/apps/plugins/deploy-compose/internal/policy"
	"github.com/Khaymah/dhow/apps/plugins/deploy-compose/internal/stack"
	"github.com/Khaymah/dhow/internal/deployrelease"
)

const otherID = "0190a1b2-0000-7000-8000-000000000002"

func TestTheOwnerOfTheContainersDecidesWhetherTheDeployMayGoOn(t *testing.T) {
	many := strings.Repeat("0123456789ab "+ownerID+"\n", 1700)
	for name, tc := range map[string]struct {
		output string
		code   string
	}{
		"no containers":              {"", ""},
		"a blank line":               {"\n", ""},
		"the same id":                {"aaaaaaaaaaaa " + ownerID + "\n", ""},
		"the same id twice":          {"aaaaaaaaaaaa " + ownerID + "\nbbbbbbbbbbbb " + ownerID + "\n", ""},
		"no label at all":            {"aaaaaaaaaaaa \n", ""},
		"no label on several":        {"aaaaaaaaaaaa \nbbbbbbbbbbbb \n", ""},
		"same and none":              {"aaaaaaaaaaaa " + ownerID + "\nbbbbbbbbbbbb \n", ""},
		"windows line ends":          {"aaaaaaaaaaaa " + ownerID + "\r\nbbbbbbbbbbbb \r\n", ""},
		"another id":                 {"aaaaaaaaaaaa " + otherID + "\n", stack.CodeForeign},
		"another id among the same":  {"aaaaaaaaaaaa " + ownerID + "\nbbbbbbbbbbbb " + otherID + "\ncccccccccccc \n", stack.CodeForeign},
		"another id last of many":    {strings.Repeat("aaaaaaaaaaaa \n", 500) + "bbbbbbbbbbbb " + otherID + "\n", stack.CodeForeign},
		"a label that is not an id":  {"aaaaaaaaaaaa web\n", stack.CodeForeign},
		"a line without a separator": {"aaaaaaaaaaaa\n", stack.CodeUnverified},
		"an output at the cap":       {many, stack.CodeUnverified},
	} {
		t.Run(name, func(t *testing.T) {
			err := stack.CheckOwner([]byte(tc.output), ownerID)
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var v *policy.Violation
			require.True(t, errors.As(err, &v), "%v", err)
			assert.Equal(t, tc.code, v.Code)
		})
	}
	var v *policy.Violation
	require.True(t, errors.As(stack.CheckOwner(nil, ""), &v))
	assert.Equal(t, stack.CodeUnverified, v.Code)
}

func psLine(owner string) func(argv []string) deployrelease.ExecResult {
	return func(argv []string) deployrelease.ExecResult {
		if len(argv) > 5 && argv[len(argv)-5] == "docker" && argv[len(argv)-4] == "ps" {
			return deployrelease.ExecResult{Output: []byte("aaaaaaaaaaaa " + owner + "\n")}
		}
		return deployrelease.ExecResult{}
	}
}

func TestAProjectOfAnotherTargetStopsTheDeployBeforeAnythingIsStartedOrRemoved(t *testing.T) {
	r := newRig(t, "a")
	r.hosts[0].docker = psLine(otherID)
	f, _ := r.deploy("r1", rollout{files: map[string]string{"compose.yaml": composeFile(1, "")}})
	require.NotNil(t, f)
	assert.Equal(t, stack.ExitPolicy, f.Exit)
	var v *policy.Violation
	require.True(t, errors.As(f, &v), "%v", f)
	assert.Equal(t, stack.CodeForeign, v.Code)
	for _, line := range r.log.forHost("a") {
		assert.NotContains(t, line, " pull ")
		assert.NotContains(t, line, " up ")
		assert.NotContains(t, line, " down ")
		assert.NotContains(t, line, " rm ")
	}
}

func TestContainersWithoutAnOwnerAreAdoptedAndGetTheLabel(t *testing.T) {
	r := newRig(t, "a")
	r.hosts[0].docker = psLine("")
	f, _ := r.deploy("r1", rollout{files: map[string]string{"compose.yaml": composeFile(1, "")}})
	require.Nil(t, f)
	assert.Contains(t, r.hosts[0].read("/srv/app/releases/r1/compose.dhow.yaml"), "io.dhow.target: "+ownerID)
	assert.Contains(t, onlyDocker(r.log.forHost("a")), up("r1"))
}

func TestTheOwnerIsListedBeforeThePullAndBeforeEveryStart(t *testing.T) {
	r := newRig(t, "a")
	f, _ := r.deploy("r1", rollout{files: map[string]string{"compose.yaml": composeFile(1, "")}})
	require.Nil(t, f)
	var order []string
	for _, line := range r.log.forHost("a") {
		switch {
		case strings.Contains(line, " docker ps "):
			order = append(order, "ps")
		case strings.HasSuffix(line, " pull --quiet"):
			order = append(order, "pull")
		case strings.Contains(line, " up "):
			order = append(order, "up")
		}
	}
	assert.Equal(t, []string{"ps", "pull", "ps", "up"}, order)
	for _, line := range r.log.forHost("a") {
		if strings.Contains(line, " docker ps ") {
			assert.Contains(t, line, "--filter=label=com.docker.compose.project=shop")
			assert.NotContains(t, line, "sh -c")
		}
	}
}

func TestAProjectThatChangesOwnerAfterThePrepareStopsTheStartAndTheRollback(t *testing.T) {
	r := newRig(t, "a")
	okDeploy(t, r, 1)
	var calls atomic.Int32
	r.hosts[0].docker = func(argv []string) deployrelease.ExecResult {
		if len(argv) > 5 && argv[len(argv)-5] == "docker" && argv[len(argv)-4] == "ps" && calls.Add(1) > 1 {
			return deployrelease.ExecResult{Output: []byte("aaaaaaaaaaaa " + otherID + "\n")}
		}
		return deployrelease.ExecResult{}
	}
	before := len(r.log.forHost("a"))
	f, _ := r.deploy("r2", rollout{files: map[string]string{"compose.yaml": composeFile(2, "")}})
	require.NotNil(t, f)
	for _, line := range r.log.forHost("a")[before:] {
		assert.NotContains(t, line, " up ", "neither the start nor the rollback ran")
	}
}
