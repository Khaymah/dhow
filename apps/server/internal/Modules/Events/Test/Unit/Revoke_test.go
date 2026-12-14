package unit_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
	events "github.com/Khaymah/dhow/apps/server/internal/Modules/Events"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Events/Models"
)

func TestARemovedMemberIsCutByAnAccessChangeWithoutWaitingForTheHeartbeat(t *testing.T) {
	r := newRig(t, events.Options{Tick: time.Hour})
	c := r.open("")
	require.Equal(t, http.StatusOK, c.status)

	r.who.set(policy.RoleDeveloper, true)
	r.service.Revocations().Bump(r.org)

	assert.True(t, c.waitClosed(), "the stream of a removed member ends at once, not at the next heartbeat")
	for {
		select {
		case f := <-c.frames:
			assert.NotEqual(t, models.NameEnd, f.Name, "a cut stream carries no end marker")
			continue
		default:
		}
		break
	}
}

func TestAnAccessChangeOfAnotherOrganizationLeavesTheStreamOpen(t *testing.T) {
	r := newRig(t, events.Options{Tick: time.Hour})
	c := r.open("")
	r.who.set(policy.RoleDeveloper, true)
	r.service.Revocations().Bump(uuid.New())

	c.silent(t, 200*time.Millisecond)
	select {
	case <-c.closed:
		t.Fatal("a bump of another organization must not touch this stream")
	default:
	}
}

func TestALoweredRoleKeepsTheStreamOpenAndStopsWhatTheNewRoleCannotSee(t *testing.T) {
	r := newRig(t, events.Options{Tick: time.Hour})
	c := r.open("")
	project := r.org

	r.publish(models.TypeApprovalRequested, "pending", &project)
	assert.Equal(t, models.TypeApprovalRequested, decode(t, c.next(t)).Type)

	r.who.set(policy.RoleViewer, false)
	r.service.Revocations().Bump(r.org)
	c.silent(t, 200*time.Millisecond)
	r.publish(models.TypeApprovalRequested, "pending", &project)
	c.silent(t, 200*time.Millisecond)
	select {
	case <-c.closed:
		t.Fatal("a lowered role keeps the stream open")
	default:
	}
}

func TestADrainEndsTheStreamWithAnEndEventThatNamesTheReason(t *testing.T) {
	r := newRig(t, events.Options{})
	c := r.open("")
	require.Equal(t, http.StatusOK, c.status)
	r.service.Drain()

	f := c.next(t)
	assert.Equal(t, models.NameEnd, f.Name)
	assert.JSONEq(t, `{"Reason":"shutdown"}`, f.Data)
	assert.True(t, c.waitClosed())
}

func TestALostListenerCutsTheStreamWithoutAnEndEvent(t *testing.T) {
	r := newRig(t, events.Options{})
	c := r.open("")
	r.service.Hub().SetHealthy(false)
	assert.True(t, c.waitClosed())
	select {
	case f := <-c.frames:
		assert.NotEqual(t, models.NameEnd, f.Name, "a stream cut by a lost listener may have missed events, so it is not an end")
	default:
	}
}

func TestNothingIsSentAfterRevocationEvenWhenAnEventIsWaitingToo(t *testing.T) {
	for range 25 {
		r := newRig(t, events.Options{Tick: time.Hour})
		c := r.open("")
		require.Equal(t, http.StatusOK, c.status)
		project := r.org

		r.who.set(policy.RoleDeveloper, true)
		r.service.Revocations().Bump(r.org)
		r.publish(models.TypeApprovalRequested, "pending", &project)

		assert.True(t, c.waitClosed())
		for {
			select {
			case f := <-c.frames:
				assert.NotEqual(t, models.NameChange, f.Name, "a removed member gets no event after the cut")
				continue
			default:
			}
			break
		}
	}
}
