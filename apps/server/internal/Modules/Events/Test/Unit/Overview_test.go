package unit_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
	events "github.com/Khaymah/dhow/apps/server/internal/Modules/Events"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Events/Models"
)

func sectionsOf(_ context.Context, org uuid.UUID, subject policy.Subject) (any, error) {
	out := map[string]int{}
	for name, action := range map[string]policy.Action{
		"Jobs": policy.JobRead, "Runners": policy.RunnerRead, "Invitations": policy.MemberManage,
		"Deployments": policy.RunRead, "Notifications": policy.OrgNotificationManage,
	} {
		if policy.Can(subject, action, policy.Resource{OrganizationID: org}) {
			out[name] = 1
		}
	}
	return out, nil
}

func overviewOf(t *testing.T, f frame) map[string]int {
	t.Helper()
	var raw struct{ Overview map[string]int }
	require.NoError(t, json.Unmarshal([]byte(f.Data), &raw))
	return raw.Overview
}

func TestAnOverviewEventCarriesOnlyTheBlocksTheMemberMayReadByTheRulesOfTheEndpoint(t *testing.T) {
	cases := map[policy.Role][]string{
		policy.RoleViewer:    {"Jobs", "Deployments"},
		policy.RoleDeveloper: {"Jobs", "Runners", "Deployments"},
		policy.RoleAdmin:     {"Jobs", "Runners", "Deployments", "Invitations", "Notifications"},
	}
	for role, want := range cases {
		t.Run(string(role), func(t *testing.T) {
			r := newRig(t, events.Options{Overview: sectionsOf})
			r.who.set(role, false)
			c := r.open("")
			r.publish(models.TypeOverviewChanged, "", nil)
			got := overviewOf(t, c.next(t))
			keys := make([]string, 0, len(got))
			for k := range got {
				keys = append(keys, k)
			}
			assert.ElementsMatch(t, want, keys)
		})
	}
}

func TestTheOverviewOfAMemberWhoseRoleWasLoweredIsBuiltFromTheNewRole(t *testing.T) {
	r := newRig(t, events.Options{Overview: sectionsOf})
	r.who.set(policy.RoleAdmin, false)
	c := r.open("")
	r.publish(models.TypeOverviewChanged, "", nil)
	assert.Contains(t, overviewOf(t, c.next(t)), "Invitations")

	r.who.set(policy.RoleViewer, false)
	time.Sleep(config.OrgEventsOverviewGap + 100*time.Millisecond)
	r.publish(models.TypeOverviewChanged, "", nil)
	got := overviewOf(t, c.next(t))
	assert.NotContains(t, got, "Invitations", "the next snapshot is built for the role the member has now")
	assert.NotContains(t, got, "Notifications")
}

func TestAnOverviewEventInsideTheGapIsAPlainHintSoTheClientFetchesIt(t *testing.T) {
	var built atomic.Int32
	r := newRig(t, events.Options{Overview: func(ctx context.Context, org uuid.UUID, s policy.Subject) (any, error) {
		built.Add(1)
		return sectionsOf(ctx, org, s)
	}})
	c := r.open("")
	r.publish(models.TypeOverviewChanged, "", nil)
	assert.NotNil(t, overviewOf(t, c.next(t)))
	r.publish(models.TypeOverviewChanged, "", nil)
	second := c.next(t)
	assert.Equal(t, models.TypeOverviewChanged, decode(t, second).Type)
	assert.Nil(t, overviewOf(t, second), "inside the gap the event is a hint and the client fetches")
	assert.EqualValues(t, 1, built.Load())
}

func TestAnOverviewThatCannotBeBuiltFallsBackToAHintAndKeepsTheStreamOpen(t *testing.T) {
	r := newRig(t, events.Options{Overview: func(context.Context, uuid.UUID, policy.Subject) (any, error) {
		return nil, errors.New("the database is slow")
	}})
	c := r.open("")
	r.publish(models.TypeOverviewChanged, "", nil)
	f := c.next(t)
	assert.Equal(t, models.TypeOverviewChanged, decode(t, f).Type)
	assert.Nil(t, overviewOf(t, f))
	r.publish(models.TypeDeploymentStarted, "running", nil)
	assert.Equal(t, models.TypeDeploymentStarted, decode(t, c.next(t)).Type)
}

func TestOnlyTheOverviewEventCarriesAnOverview(t *testing.T) {
	r := newRig(t, events.Options{Overview: sectionsOf})
	c := r.open("")
	project := uuid.New()
	r.publish(models.TypeDeploymentFinished, "failed", &project)
	f := c.next(t)
	assert.Equal(t, models.TypeDeploymentFinished, decode(t, f).Type)
	assert.Nil(t, overviewOf(t, f))
}

func TestABurstOfOverviewChangesInOneBatchIsBuiltOnceAndEveryEventCarriesIt(t *testing.T) {
	var built atomic.Int32
	r := newRig(t, events.Options{Overview: func(ctx context.Context, org uuid.UUID, s policy.Subject) (any, error) {
		built.Add(1)
		return sectionsOf(ctx, org, s)
	}})
	from := r.service.Hub().Now()
	for range 5 {
		r.publish(models.TypeOverviewChanged, "", nil)
	}
	c := r.open(from.ID())
	for range 5 {
		assert.NotNil(t, overviewOf(t, c.next(t)))
	}
	assert.EqualValues(t, 1, built.Load(), "the snapshot of a batch is built once")
}
