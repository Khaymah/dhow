package e2e_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo/feedtest"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const installedVersion = "0.1.0"

type rig struct {
	t     *testing.T
	clock *apptest.Clock
	feed  *feedtest.Feed
	srv   *httptest.Server
	dials atomic.Int64
	env   *apptest.Env
	owner *apptest.Client
	setup apptest.SetupDetails
}

type wrapSource func(updatefeed.Source) updatefeed.Source

func network(dials *atomic.Int64) updatefeed.NetworkOptions {
	return updatefeed.NetworkOptions{
		Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, AllowHTTP: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			dials.Add(1)
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
}

func (r *rig) client(wrap wrapSource) *updatefeed.Client {
	r.t.Helper()
	n := network(&r.dials)
	meta, err := updatefeed.NewHTTPSource(r.srv.URL+feedtest.MetadataPrefix, updatefeed.MetadataClient(n), true)
	require.NoError(r.t, err)
	targets, err := updatefeed.NewHTTPSource(r.srv.URL+feedtest.TargetsPrefix, updatefeed.TargetsClient(n), true)
	require.NoError(r.t, err)
	var source updatefeed.Source = meta
	if wrap != nil {
		source = wrap(meta)
	}
	client, err := updatefeed.New(updatefeed.Options{Root: r.feed.Root, Metadata: source, Targets: targets, Now: r.clock.Now})
	require.NoError(r.t, err)
	return client
}

func newRig(t *testing.T, options apptest.Options, wrap wrapSource) *rig {
	t.Helper()
	r := &rig{t: t, clock: apptest.NewClock(time.Now().UTC().Truncate(time.Second))}
	r.feed = feedtest.New(t, r.clock.Now())
	r.feed.Release("0.2.0")
	r.srv = r.feed.Serve()
	options.Clock = r.clock
	options.Version = installedVersion
	options.UpdateFeed = r.client(wrap)
	r.env = apptest.NewWithOptions(t, options)
	r.owner, r.setup = r.env.SetupAndLogin()
	return r
}

type status struct {
	Enabled         bool
	Policy          string
	EffectivePolicy string
	Available       bool
	LastErrorCode   string
	Expired         bool
	Latest          *struct {
		Version  string
		Security struct{ Severity string }
	}
}

func (r *rig) check() status {
	r.t.Helper()
	r.clock.Advance(2 * time.Minute)
	res := r.owner.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/check"})
	if res.Status == http.StatusUnauthorized {
		r.owner, _ = r.env.Login(r.setup.Email, r.setup.Password)
		res = r.owner.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/check"})
	}
	require.Equal(r.t, http.StatusOK, res.Status, string(res.Raw))
	var s status
	res.Decode(r.t, &s)
	return s
}

func (r *rig) sealed() []byte {
	r.t.Helper()
	var raw []byte
	require.NoError(r.t, r.env.Pool.QueryRow(r.t.Context(), `SELECT "StateSealed" FROM "UpdateFeedState"`).Scan(&raw))
	return raw
}

func (r *rig) release(version, severity string) {
	r.t.Helper()
	rel, err := tufrepo.BuildRelease(tufrepo.BuildInput{
		Version: version, Kind: "patch", Date: r.clock.Now(), DistDir: r.feed.Dist(version),
		Image:   updatefeed.Image{Repository: "ghcr.io/khaymah/dhow", IndexDigest: "sha256:" + strings.Repeat("a", 64)},
		NotesAr: "ملاحظات", NotesEn: "notes",
		Inputs: tufrepo.Inputs{
			Security: updatefeed.Security{Severity: severity, Advisories: []string{"GHSA-2222-3333-4444"}},
			Runner:   []int{1}, Spec: []int{1}, Actions: []updatefeed.Action{},
		},
	})
	require.NoError(r.t, err)
	body, err := tufrepo.EncodeRelease(rel)
	require.NoError(r.t, err)
	r.feed.SetAsset("v"+version+"/"+updatefeed.ReleaseTargetName, body)
	add, err := tufrepo.ReleaseTargets(rel, body)
	require.NoError(r.t, err)
	latest, _ := tufrepo.Latest(r.feed.Dir, "targets")
	unsigned, err := tufrepo.BuildTargets(r.feed.Read(tufrepo.VersionedName(latest, "targets")), add, r.clock.Now())
	require.NoError(r.t, err)
	signed, v, err := tufrepo.SignTargets(unsigned, r.feed.Targets, r.feed.Root, r.clock.Now())
	require.NoError(r.t, err)
	r.feed.Write(tufrepo.VersionedName(v, "targets"), signed)
	r.feed.Online(r.clock.Now())
}
