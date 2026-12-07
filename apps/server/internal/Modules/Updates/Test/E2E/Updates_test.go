package e2e_test

import (
	"bytes"
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo/feedtest"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

func TestAVerifiedFeedIsStoredSealedAndShownToTheOwner(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	s := r.check()
	assert.True(t, s.Enabled)
	assert.True(t, s.Available)
	require.NotNil(t, s.Latest)
	assert.Equal(t, "0.2.0", s.Latest.Version)
	assert.Equal(t, "notify", s.EffectivePolicy)

	sealed := r.sealed()
	require.NotEmpty(t, sealed)
	assert.Equal(t, byte(3), sealed[0], "the state is in the envelope format")
	for _, plain := range []string{"TimestampVersion", "RootVersion", "signed", "ETag"} {
		assert.False(t, bytes.Contains(sealed, []byte(plain)), "%s must not be readable in the database", plain)
	}
	var columns int
	require.NoError(t, r.env.Pool.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'UpdateFeedState' AND column_name IN ('Root', 'RootVersion', 'TimestampVersion', 'SnapshotVersion', 'TargetsVersion', 'ETag')`).Scan(&columns))
	assert.Zero(t, columns, "no column mirrors a field of the trusted state")
}

func TestAStateThatCannotBeOpenedIsVerifiedAgainFromTheBuiltInRoot(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	r.check()
	good := r.sealed()
	planted := append([]byte{3}, bytes.Repeat([]byte{7}, 80)...)
	for name, value := range map[string][]byte{"garbage": planted, "empty": nil} {
		_, err := r.env.Pool.Exec(t.Context(), `UPDATE "UpdateFeedState" SET "StateSealed" = $1`, value)
		require.NoError(t, err, name)
		s := r.check()
		assert.Empty(t, s.LastErrorCode, name)
		require.NotNil(t, s.Latest, name)
		assert.NotEqual(t, planted, r.sealed(), name)
		assert.NotEqual(t, good, r.sealed(), "a state is sealed again with a new nonce")
	}
}

func TestARefusedFeedLeavesTheStoredStateAsItWas(t *testing.T) {
	cases := map[string]struct {
		code   string
		mutate func(r *rig, old []byte)
	}{
		"a wrong signature": {updatefeed.CodeSignatureInvalid, func(r *rig, _ []byte) {
			data := r.feed.Read(tufrepo.TimestampFile)
			i := bytes.Index(data, []byte(`"sig": "`)) + len(`"sig": "`) + 5
			if data[i] == '0' {
				data[i] = '1'
			} else {
				data[i] = '0'
			}
			r.feed.Write(tufrepo.TimestampFile, data)
		}},
		"a lower metadata version": {updatefeed.CodeRollback, func(r *rig, old []byte) { r.feed.Write(tufrepo.TimestampFile, old) }},
		"an expired timestamp":     {updatefeed.CodeExpired, func(r *rig, _ []byte) { r.clock.Advance(9 * 24 * time.Hour) }},
		"a root outside the chain": {updatefeed.CodeSignatureInvalid, func(r *rig, _ []byte) {
			other := feedtest.New(t, r.clock.Now())
			r.feed.Write("2.root.json", other.SignRoot(2, r.clock.Now().Add(tufrepo.RootLifetime), other.RootKeys...))
		}},
		"an oversized file": {updatefeed.CodeTooLarge, func(r *rig, _ []byte) {
			r.feed.Write(tufrepo.TimestampFile, bytes.Repeat([]byte("x"), updatefeed.MaxTimestampBytes+1))
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, apptest.Options{}, nil)
			r.check()
			old := r.feed.Read(tufrepo.TimestampFile)
			r.clock.Advance(time.Hour)
			r.feed.Online(r.clock.Now())
			r.check()
			before := r.sealed()
			c.mutate(r, old)
			s := r.check()
			assert.Equal(t, c.code, s.LastErrorCode)
			assert.Equal(t, before, r.sealed(), "the stored state is untouched")
			require.NotNil(t, s.Latest, "the last verified release is still shown")
			assert.Equal(t, "0.2.0", s.Latest.Version)
		})
	}
}

func TestCheckOffMakesNoConnectionAtAll(t *testing.T) {
	off := apptest.Options{Profile: func(c *config.Config) { c.SetEnvSetting(settingspec.EnvUpdateCheck, "off") }}
	r := newRig(t, off, nil)
	require.NoError(t, r.env.Wired.Updates.Tick(t.Context()))
	res := r.owner.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/check"})
	assert.Equal(t, http.StatusConflict, res.Status)
	require.NotNil(t, res.Error)
	assert.Equal(t, "UPDATE_CHECK_OFF", res.Error.Code)
	get := r.owner.Get("/system/updates")
	require.Equal(t, http.StatusOK, get.Status, string(get.Raw))
	var s status
	get.Decode(t, &s)
	assert.False(t, s.Enabled)
	assert.Zero(t, r.dials.Load(), "the dialer was never called")
	assert.Empty(t, r.feedRequests())

	on := newRig(t, apptest.Options{}, nil)
	require.NoError(t, on.env.Wired.Updates.Tick(t.Context()))
	assert.Positive(t, on.dials.Load(), "control: the same setup connects when the check is on")
}

func (r *rig) feedRequests() []string {
	_, paths := r.feed.Requests()
	return paths
}

func TestRequestsCarryOnlyUserAgentAcceptAndIfNoneMatch(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	r.check()
	r.check()
	headers, paths := r.feed.Requests()
	require.NotEmpty(t, headers)
	for i, h := range headers {
		for name := range h {
			assert.Contains(t, []string{"User-Agent", "Accept", "If-None-Match"}, name, "%s was sent to %s", name, paths[i])
		}
		assert.Equal(t, "Dhow", h.Get("User-Agent"))
	}
}

type gate struct {
	updatefeed.Source
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *gate) Fetch(ctx context.Context, name string, limit int64, etag string) (updatefeed.Document, error) {
	g.once.Do(func() { close(g.entered) })
	select {
	case <-g.release:
	case <-ctx.Done():
	}
	return g.Source.Fetch(ctx, name, limit, etag)
}

func TestASecondInstanceDoesNotCheckWhileTheFirstHoldsTheLock(t *testing.T) {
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
		t.Fatal("the first instance never started its check")
	}
	before := len(r.feedRequests())

	var secondRequests int
	second, err := updates.NewService(updates.Options{
		DB: r.env.Pool, StateKey: bytes.Repeat([]byte{7}, 32), Feed: r.client(func(next updatefeed.Source) updatefeed.Source {
			return countingSource{Source: next, n: &secondRequests}
		}),
		Values: r.env.Wired.Values, Settings: func() settingspec.Updates { return settingspec.Defaults().Updates },
		Version: installedVersion, Bus: r.env.Wired.Bus, Log: r.env.Wired.Options.Log, Now: r.clock.Now,
	})
	require.NoError(t, err)
	require.NoError(t, second.Tick(t.Context()))
	assert.Zero(t, secondRequests, "the second instance made no request")
	assert.Len(t, r.feedRequests(), before)

	close(g.release)
	require.NoError(t, <-done)
	s := r.owner.Get("/system/updates")
	require.Equal(t, http.StatusOK, s.Status)
	assert.Contains(t, string(s.Raw), `"Version":"0.2.0"`)
}

type countingSource struct {
	updatefeed.Source
	n *int
}

func (c countingSource) Fetch(ctx context.Context, name string, limit int64, etag string) (updatefeed.Document, error) {
	*c.n++
	return c.Source.Fetch(ctx, name, limit, etag)
}

func TestOnlyTheInstanceOwnerSeesThePolicyAndTheFeed(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	org := r.env.OrganizationID(apptest.DefaultSetup().OrgSlug)
	for _, role := range []string{"admin", "maintainer", "developer", "viewer"} {
		member := r.env.SeedSession(r.env.SeedUser(org, role+"-updates@example.com", "a long password for "+role, role))
		for _, path := range []string{"/system/updates", "/instance/settings"} {
			res := member.Get(path)
			assert.Equal(t, http.StatusForbidden, res.Status, role+" "+path)
			assert.NotContains(t, string(res.Raw), "EffectivePolicy")
			assert.NotContains(t, string(res.Raw), `"Policy"`)
		}
		res := member.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/check"})
		assert.Equal(t, http.StatusForbidden, res.Status, role)
	}
	assert.Zero(t, r.dials.Load(), "a refused member started no check")
	assert.Equal(t, http.StatusUnauthorized, (&apptest.Client{Env: r.env}).Get("/system/updates").Status)
}

func TestASecurityReleaseQueuesOneMailPerOwnerAndNeverTwice(t *testing.T) {
	mail := &apptest.FakeMailer{}
	r := newRig(t, apptest.Options{Mailer: mail}, nil)
	r.release("0.2.1", "high")
	s := r.check()
	require.NotNil(t, s.Latest)
	assert.Equal(t, "0.2.1", s.Latest.Version)
	assert.Equal(t, "high", s.Latest.Security.Severity)
	r.clock.Advance(time.Hour)
	r.feed.Online(r.clock.Now())
	r.check()
	var queued int
	require.NoError(t, r.env.Pool.QueryRow(t.Context(), `SELECT count(*) FROM "NotificationOutbox" WHERE "EventName" = 'system.updates.security_mail'`).Scan(&queued))
	assert.Equal(t, 1, queued)
	require.NoError(t, r.env.Wired.Notifications.Drain(t.Context()))
	sent := mail.Messages()
	require.Len(t, sent, 1)
	assert.Contains(t, sent[0].Subject, "0.2.1")
	assert.Contains(t, sent[0].Body, "GHSA-2222-3333-4444")
	assert.NotContains(t, sent[0].Subject, "\n")
}

func TestAnUnreachableFeedIsReportedAndRetriedLater(t *testing.T) {
	r := newRig(t, apptest.Options{}, nil)
	r.srv.Close()
	s := r.check()
	assert.Equal(t, updatefeed.CodeUnreachable, s.LastErrorCode)
	assert.Nil(t, s.Latest)
	var next time.Time
	require.NoError(t, r.env.Pool.QueryRow(t.Context(), `SELECT "NextCheckAt" FROM "UpdateFeedState"`).Scan(&next))
	assert.True(t, next.After(r.clock.Now().Add(30*time.Minute)), "a failed check waits before the next try")
}
