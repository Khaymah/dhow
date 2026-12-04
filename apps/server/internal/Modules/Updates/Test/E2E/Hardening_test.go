package e2e_test

import (
	"bytes"
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

func (r *rig) audited(action string) int {
	r.t.Helper()
	var n int
	require.NoError(r.t, r.env.Pool.QueryRow(r.t.Context(), `SELECT count(*) FROM "AuditEvents" WHERE "Action" = $1`, action).Scan(&n))
	return n
}

func (r *rig) post() apptest.Response {
	return r.owner.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/check"})
}

func TestAnAPITokenCannotReadOrChangeTheUpdates(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	var owner uuid.UUID
	require.NoError(t, r.env.Pool.QueryRow(t.Context(), `SELECT "Id" FROM "Users" WHERE "IsInstanceOwner"`).Scan(&owner))
	org := r.env.OrganizationID(apptest.DefaultSetup().OrgSlug)
	token := r.env.SeedAPIToken(owner, org)
	for _, req := range []apptest.Request{
		{Method: http.MethodGet, Path: "/system/updates"},
		{Method: http.MethodPost, Path: "/system/updates/check"},
		{Method: http.MethodPut, Path: "/instance/settings/updates", Body: map[string]any{"Version": 0, "Policy": "all"}},
	} {
		res := r.env.Bearer(token.Value, req)
		assert.Contains(t, []int{http.StatusForbidden, http.StatusUnauthorized}, res.Status, req.Method+" "+req.Path)
		assert.NotContains(t, string(res.Raw), "EffectivePolicy")
	}
	assert.Zero(t, r.dials.Load(), "a refused token started no check")
}

func TestOnlyTheInstanceOwnerChangesTheUpdateSettings(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	org := r.env.OrganizationID(apptest.DefaultSetup().OrgSlug)
	for _, role := range []string{"admin", "maintainer", "developer", "viewer"} {
		member := r.env.SeedSession(r.env.SeedUser(org, role+"-put@example.com", "a long password for "+role, role))
		res := member.Do(apptest.Request{Method: http.MethodPut, Path: "/instance/settings/updates", Body: map[string]any{"Version": 0, "Check": "off"}})
		assert.Equal(t, http.StatusForbidden, res.Status, role)
	}
	assert.Equal(t, http.StatusOK, r.owner.Get("/system/updates").Status)
	var s status
	res := r.owner.Get("/system/updates")
	res.Decode(t, &s)
	assert.True(t, s.Enabled, "nothing a member sent changed the setting")
}

func TestAStateSavedByAnotherInstanceDuringACheckIsNotOverwritten(t *testing.T) {
	g := &gate{entered: make(chan struct{}), release: make(chan struct{})}
	r := newRig(t, apptest.Options{}, func(next updatefeed.Source) updatefeed.Source {
		g.Source = next
		return g
	})
	done := make(chan error, 1)
	go func() { done <- r.env.Wired.Updates.Tick(context.Background()) }()
	select {
	case <-g.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the check never started")
	}
	newer := append([]byte{3}, bytes.Repeat([]byte{9}, 80)...)
	_, err := r.env.Pool.Exec(t.Context(), `UPDATE "UpdateFeedState" SET "StateSealed" = $1`, newer)
	require.NoError(t, err)
	close(g.release)
	require.NoError(t, <-done)
	assert.Equal(t, newer, r.sealed(), "an older result did not replace the newer state")
	var verified *time.Time
	require.NoError(t, r.env.Pool.QueryRow(t.Context(), `SELECT "VerifiedAt" FROM "UpdateFeedState"`).Scan(&verified))
	assert.Nil(t, verified, "the dropped result was not recorded as verified")
}

func TestAThrottledManualCheckIsRefusedAndLeavesNoAuditEvent(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	r.clock.Advance(2 * time.Minute)
	first := r.post()
	require.Equal(t, http.StatusOK, first.Status, string(first.Raw))
	second := r.post()
	assert.Equal(t, http.StatusTooManyRequests, second.Status)
	require.NotNil(t, second.Error)
	assert.Equal(t, "RATE_LIMITED", second.Error.Code)
	assert.NotEmpty(t, second.Header.Get("Retry-After"))
	assert.Equal(t, 1, r.audited("system.updates.check_requested"))
}

func TestConcurrentManualChecksAreAuditedOnlyWhenTheyRan(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	r.clock.Advance(2 * time.Minute)
	const callers = 6
	var wg sync.WaitGroup
	statuses := make(chan int, callers)
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- r.post().Status
		}()
	}
	wg.Wait()
	close(statuses)
	ran := 0
	for code := range statuses {
		switch code {
		case http.StatusOK:
			ran++
		default:
			assert.Equal(t, http.StatusTooManyRequests, code)
		}
	}
	require.Positive(t, ran)
	assert.Equal(t, ran, r.audited("system.updates.check_requested"))
}

func TestAnUnreadableStateIsReportedOnceAndKeptUntilAVerifiedCheck(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	r.check()
	planted := append([]byte{3}, bytes.Repeat([]byte{7}, 80)...)
	_, err := r.env.Pool.Exec(t.Context(), `UPDATE "UpdateFeedState" SET "StateSealed" = $1`, planted)
	require.NoError(t, err)
	r.srv.Close()
	for range 2 {
		s := r.check()
		assert.Equal(t, updatefeed.CodeUnreachable, s.LastErrorCode)
		assert.Equal(t, planted, r.sealed(), "the old row stays until a check verifies")
	}
	assert.Equal(t, 1, r.audited("system.updates.state_reset"))
	facts, ok := r.env.Wired.Updates.Facts(t.Context())
	require.True(t, ok)
	assert.True(t, facts.StateReset)
}

func TestAVerifiedCheckClearsTheStateResetWarning(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	r.check()
	planted := append([]byte{3}, bytes.Repeat([]byte{7}, 80)...)
	_, err := r.env.Pool.Exec(t.Context(), `UPDATE "UpdateFeedState" SET "StateSealed" = $1`, planted)
	require.NoError(t, err)
	r.check()
	assert.Equal(t, 1, r.audited("system.updates.state_reset"))
	facts, ok := r.env.Wired.Updates.Facts(t.Context())
	require.True(t, ok)
	assert.False(t, facts.StateReset)
	assert.NotEqual(t, planted, r.sealed())
}
