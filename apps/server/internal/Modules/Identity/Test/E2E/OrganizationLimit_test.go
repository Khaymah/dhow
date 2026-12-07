package e2e_test

import (
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func anyUserEnv(t *testing.T) *apptest.Env {
	t.Helper()
	return apptest.NewWithOptions(t, apptest.Options{Profile: func(c *config.Config) { c.SetEnvSetting(config.EnvOrgCreation, config.OrgCreationAnyUser) }})
}

func TestAUserCannotOwnMoreOrganizationsThanTheLimit(t *testing.T) {
	env := anyUserEnv(t)
	_, d := env.SetupAndLogin()
	viewer, _ := env.SignedIn(env.OrganizationID(d.OrgSlug), "viewer@example.com", "viewer")
	for i := range config.OrganizationsPerUserMax {
		res := createOrg(viewer, fmt.Sprintf("Org %d", i), fmt.Sprintf("org-%d", i))
		require.Equal(t, http.StatusCreated, res.Status, "organization %d: %s", i, string(res.Raw))
	}
	over := createOrg(viewer, "One too many", "one-too-many")
	assert.Equal(t, http.StatusConflict, over.Status)
	assert.Equal(t, "ORGANIZATION_LIMIT", over.Error.Code)
	assert.Equal(t, config.OrganizationsPerUserMax+1, len(viewer.Me().Memberships))
}

func TestParallelCreationsCannotPassTheOrganizationLimit(t *testing.T) {
	env := anyUserEnv(t)
	_, d := env.SetupAndLogin()
	viewer, _ := env.SignedIn(env.OrganizationID(d.OrgSlug), "viewer@example.com", "viewer")
	const burst = 30
	statuses := make(chan int, burst)
	var wg sync.WaitGroup
	for i := range burst {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- createOrg(viewer, fmt.Sprintf("Burst %d", i), fmt.Sprintf("burst-%d", i)).Status
		}()
	}
	wg.Wait()
	close(statuses)
	created := 0
	for status := range statuses {
		if status == http.StatusCreated {
			created++
		}
	}
	assert.Equal(t, config.OrganizationsPerUserMax, created)
}

func TestTheInstanceOwnerIsNotLimited(t *testing.T) {
	env := apptest.New(t)
	owner, _ := env.SetupAndLogin()
	for i := range config.OrganizationsPerUserMax + 2 {
		res := createOrg(owner, fmt.Sprintf("Owner Org %d", i), fmt.Sprintf("owner-org-%d", i))
		require.Equal(t, http.StatusCreated, res.Status, "organization %d: %s", i, string(res.Raw))
	}
}
