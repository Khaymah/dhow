package e2e_test

import (
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stagingPath = "/srv/staging"

func composeSettings(project string) map[string]any {
	return map[string]any{"Compose": map[string]any{"ProjectName": project, "ComposeFile": "compose.yaml"}}
}

func composeBody(w world, name, project, deployPath string, hosts ...map[string]any) map[string]any {
	body := w.targetBody(name, hosts...)
	body["Kind"] = "compose"
	body["DeployPath"] = deployPath
	if project != "" {
		body["Settings"] = composeSettings(project)
	}
	return body
}

func composeWorld(t *testing.T) world {
	t.Helper()
	w := newTargetWorld(t)
	w.production(t)
	decodeEnvironment(t, w)
	return w
}

func TestTwoComposeTargetsCannotShareAProjectNameOnTheSameHost(t *testing.T) {
	w := composeWorld(t)
	first := decodeTarget(t, w.createTarget(w.owner, "production", composeBody(w, "web", "", "/srv/web")), http.StatusCreated)
	assert.Equal(t, "web", first.Settings.Compose.ProjectName)

	requireError(t, w.createTarget(w.owner, "staging", composeBody(w, "web", "", stagingPath)), http.StatusConflict, "COMPOSE_PROJECT_TAKEN")
	requireError(t, w.createTarget(w.owner, "staging", composeBody(w, "stg", "web", stagingPath)), http.StatusConflict, "COMPOSE_PROJECT_TAKEN")

	otherPort := composeBody(w, "web", "", stagingPath, hostEntry(publicHost, 2202))
	decodeTarget(t, w.createTarget(w.owner, "staging", otherPort), http.StatusCreated)

	renamed := composeBody(w, "web-two", "web-staging", "/srv/staging2")
	decodeTarget(t, w.createTarget(w.owner, "staging", renamed), http.StatusCreated)
}

func TestTheSameNameOfASshTargetIsNotAComposeProject(t *testing.T) {
	w := composeWorld(t)
	ssh := w.targetBody("web")
	ssh["DeployPath"] = "/srv/ssh-web"
	decodeTarget(t, w.createTarget(w.owner, "production", ssh), http.StatusCreated)
	decodeTarget(t, w.createTarget(w.owner, "staging", composeBody(w, "web", "", stagingPath)), http.StatusCreated)
}

func TestARemovedComposeTargetFreesItsProjectName(t *testing.T) {
	w := composeWorld(t)
	first := decodeTarget(t, w.createTarget(w.owner, "production", composeBody(w, "web", "", "/srv/web")), http.StatusCreated)
	requireError(t, w.createTarget(w.owner, "staging", composeBody(w, "web", "", stagingPath)), http.StatusConflict, "COMPOSE_PROJECT_TAKEN")
	removed := w.targetCall(w.owner, http.MethodPost, "production", "/web/remove", map[string]any{"CurrentFactor": w.ownerFactor()})
	require.Equal(t, http.StatusOK, removed.Status, string(removed.Raw))
	assert.NotEmpty(t, first.Id)
	decodeTarget(t, w.createTarget(w.owner, "staging", composeBody(w, "web", "", stagingPath)), http.StatusCreated)
}

func TestChangingTheProjectNameOrTheHostsCannotTakeAProjectThatIsInUse(t *testing.T) {
	w := composeWorld(t)
	decodeTarget(t, w.createTarget(w.owner, "production", composeBody(w, "web", "", "/srv/web")), http.StatusCreated)
	staging := decodeTarget(t, w.createTarget(w.owner, "staging", composeBody(w, "web", "web-staging", stagingPath)), http.StatusCreated)

	taken := w.targetCall(w.owner, http.MethodPut, "staging", "/web", map[string]any{
		"Version": staging.Version, "CurrentFactor": w.ownerFactor(),
		"Settings": composeSettings("web"),
	})
	requireError(t, taken, http.StatusConflict, "COMPOSE_PROJECT_TAKEN")

	free := decodeTarget(t, w.targetCall(w.owner, http.MethodPut, "staging", "/web", map[string]any{
		"Version": staging.Version, "CurrentFactor": w.ownerFactor(),
		"Settings": composeSettings("web-stg"),
	}), http.StatusOK)
	assert.Equal(t, "web-stg", free.Settings.Compose.ProjectName)
	assert.Greater(t, free.Version, staging.Version)
}

func TestAddingOrMovingAHostCannotLandOnAProjectThatIsInUse(t *testing.T) {
	w := composeWorld(t)
	decodeTarget(t, w.createTarget(w.owner, "production", composeBody(w, "web", "", "/srv/web", hostEntry(publicHost, 2201))), http.StatusCreated)
	staging := decodeTarget(t, w.createTarget(w.owner, "staging", composeBody(w, "stg", "web", stagingPath, hostEntry(publicHost, 2202))), http.StatusCreated)

	add := w.targetCall(w.owner, http.MethodPost, "staging", "/stg/hosts", map[string]any{
		"Version": staging.Version, "Host": publicHost, "Port": 2201, "CurrentFactor": w.ownerFactor(),
	})
	requireError(t, add, http.StatusConflict, "COMPOSE_PROJECT_TAKEN")

	move := w.targetCall(w.owner, http.MethodPut, "staging", "/stg/hosts/"+staging.Hosts[0].Id, map[string]any{
		"Version": staging.Version, "Port": 2201, "CurrentFactor": w.ownerFactor(),
	})
	requireError(t, move, http.StatusConflict, "COMPOSE_PROJECT_TAKEN")

	ok := decodeTarget(t, w.targetCall(w.owner, http.MethodPost, "staging", "/stg/hosts", map[string]any{
		"Version": staging.Version, "Host": publicHost, "Port": 2203, "CurrentFactor": w.ownerFactor(),
	}), http.StatusOK)
	assert.Len(t, ok.Hosts, 2)
}

func TestTwoCreatesAtTheSameTimeLeaveOneComposeTarget(t *testing.T) {
	w := composeWorld(t)
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	for i, env := range []string{"production", "staging"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			path := "/srv/" + env
			statuses[i] = w.createTarget(w.owner, env, composeBody(w, "web", "", path)).Status
		}()
	}
	wg.Wait()
	assert.ElementsMatch(t, []int{http.StatusCreated, http.StatusConflict}, statuses)
}
