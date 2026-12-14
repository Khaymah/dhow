package e2e_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
)

func (w world) removeMember(t *testing.T, user uuid.UUID) {
	t.Helper()
	_, err := w.env.Pool.Exec(context.Background(), `UPDATE "Memberships" SET "IsDeleted" = true WHERE "UserId" = $1 AND "OrganizationId" = $2`, user, w.org)
	require.NoError(t, err)
	require.NoError(t, w.env.Wired.Options.Events.Handle(context.Background(), eventbus.Event{
		Name: eventbus.IdentityMemberRemoved,
		Payload: eventbus.Audited{
			OrganizationIDs: []uuid.UUID{w.org}, TargetType: "user", TargetID: user.String(),
		},
	}))
}

func TestARemovedMemberLosesTheLogStreamBeforeTheHeartbeat(t *testing.T) {
	w := newWorld(t)
	id, _, _ := w.running(t)
	require.Eventually(t, w.env.Wired.Options.Events.Hub().Healthy, eventWait, 10*time.Millisecond)
	dev, devID := w.env.SignedIn(w.org, "dev-cut-log@example.com", "developer")
	srv := w.env.Serve()
	s := dev.OpenStream(t, srv, apptest.LogStreamPath(w.org, id), nil)
	require.Equal(t, http.StatusOK, s.Status, s.Body)
	nextStatus(t, s, "status")

	started := time.Now()
	w.removeMember(t, devID)

	assert.True(t, s.WaitClosed(eventWait), "the stream is cut by the access change, not by the next heartbeat")
	assert.Less(t, time.Since(started), config.LogStreamTick/2)
	for {
		ev, err := s.Next(50 * time.Millisecond)
		if err != nil {
			break
		}
		assert.NotEqual(t, "end", ev.Name, "a cut stream is not an end")
	}
}

func TestNoLogChunkIsSentToARemovedMemberEvenWhenOneIsWaiting(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	require.Eventually(t, w.env.Wired.Options.Events.Hub().Healthy, eventWait, 10*time.Millisecond)
	dev, devID := w.env.SignedIn(w.org, "dev-cut-chunk@example.com", "developer")
	srv := w.env.Serve()
	s := dev.OpenStream(t, srv, apptest.LogStreamPath(w.org, id), nil)
	require.Equal(t, http.StatusOK, s.Status, s.Body)
	nextStatus(t, s, "status")

	w.removeMember(t, devID)
	r.MustAppend(g.Ref, apptest.Chunk(1, "after the removal\n"))

	assert.True(t, s.WaitClosed(eventWait))
	for {
		ev, err := s.Next(50 * time.Millisecond)
		if err != nil {
			break
		}
		assert.NotEqual(t, "chunk", ev.Name, "a removed member gets no chunk after the cut")
	}
}
