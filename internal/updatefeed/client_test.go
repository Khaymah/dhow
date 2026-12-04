package updatefeed_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo/feedtest"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

var start = time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)

type rig struct {
	feed   *feedtest.Feed
	srv    *httptest.Server
	client *updatefeed.Client
	clock  *time.Time
}

func loopback() updatefeed.NetworkOptions {
	return updatefeed.NetworkOptions{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, AllowHTTP: true}
}

func newRig(t *testing.T, handler func(http.Handler) http.Handler) *rig {
	t.Helper()
	feed := feedtest.New(t, start)
	feed.Release("0.2.0")
	h := feed.Handler()
	if handler != nil {
		h = handler(h)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	clock := start
	return &rig{feed: feed, srv: srv, clock: &clock, client: clientFor(t, feed.Root, srv.URL, &clock)}
}

func clientFor(t *testing.T, root []byte, base string, clock *time.Time) *updatefeed.Client {
	t.Helper()
	meta, err := updatefeed.NewHTTPSource(base+feedtest.MetadataPrefix, updatefeed.MetadataClient(loopback()), true)
	require.NoError(t, err)
	targets, err := updatefeed.NewHTTPSource(base+feedtest.TargetsPrefix, updatefeed.TargetsClient(loopback()), true)
	require.NoError(t, err)
	client, err := updatefeed.New(updatefeed.Options{Root: root, Metadata: meta, Targets: targets, Now: func() time.Time { return *clock }})
	require.NoError(t, err)
	return client
}

func (r *rig) refresh(t *testing.T, state updatefeed.State) (updatefeed.Result, error) {
	t.Helper()
	return r.client.Refresh(context.Background(), state)
}

func (r *rig) refuse(t *testing.T, state updatefeed.State, code string) {
	t.Helper()
	before := state
	before.Root = bytes.Clone(state.Root)
	result, err := r.refresh(t, state)
	require.Error(t, err)
	assert.Equal(t, code, updatefeed.Code(err), err.Error())
	assert.Equal(t, updatefeed.Result{}, result)
	assert.Equal(t, before, state, "a refusal must leave the trusted state as it was")
}

func TestFeedBuiltByTheToolVerifiesFromScratch(t *testing.T) {
	r := newRig(t, nil)
	result, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	assert.False(t, result.Unchanged)
	assert.Equal(t, int64(1), result.State.RootVersion)
	assert.Positive(t, result.State.TimestampVersion)
	assert.Positive(t, result.State.SnapshotVersion)
	assert.Positive(t, result.State.TargetsVersion)
	assert.Equal(t, start, result.State.VerifiedAt)
	assert.Contains(t, result.Targets, "v0.2.0/dhow-release.json")
	assert.Contains(t, result.Targets, "v0.2.0/dhow-server_0.2.0_linux_amd64.tar.gz")
	release, err := r.client.Release(context.Background(), "0.2.0", result.Targets)
	require.NoError(t, err)
	assert.Equal(t, "0.2.0", release.Version)
	assert.Equal(t, updatefeed.ChannelStable, release.Channel)
	assert.False(t, result.ClockSkewed)
}

func TestSecondRefreshIsAnswered304AndStillExpires(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	second, err := r.refresh(t, first.State)
	require.NoError(t, err)
	assert.True(t, second.Unchanged)
	assert.Equal(t, first.State, second.State)
	*r.clock = first.State.TimestampExpires.Add(time.Second)
	r.refuse(t, first.State, updatefeed.CodeExpired)
}

func TestAnExpiredTimestampIsRefused(t *testing.T) {
	r := newRig(t, nil)
	*r.clock = start.Add(8 * 24 * time.Hour)
	r.refuse(t, updatefeed.State{}, updatefeed.CodeExpired)
}

func TestAnOldTimestampIsRefusedAsARollback(t *testing.T) {
	r := newRig(t, nil)
	old := r.feed.Read(tufrepo.TimestampFile)
	r.feed.Online(start.Add(time.Hour))
	trusted, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	r.feed.Write(tufrepo.TimestampFile, old)
	r.refuse(t, trusted.State, updatefeed.CodeRollback)
}

func TestLowerMetadataVersionsAreRefusedAsARollback(t *testing.T) {
	r := newRig(t, nil)
	trusted, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	cases := map[string]func(*updatefeed.State){
		"timestamp version": func(s *updatefeed.State) { s.TimestampVersion += 5; s.ETag = "" },
		"timestamp expiry":  func(s *updatefeed.State) { s.TimestampExpires = s.TimestampExpires.Add(time.Hour); s.ETag = "" },
		"snapshot version":  func(s *updatefeed.State) { s.SnapshotVersion += 5; s.ETag = "" },
		"targets version":   func(s *updatefeed.State) { s.TargetsVersion += 5; s.ETag = "" },
		"root version":      func(s *updatefeed.State) { s.RootVersion += 5 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			state := trusted.State
			change(&state)
			r.refuse(t, state, updatefeed.CodeRollback)
		})
	}
}

func TestARootOutsideTheChainIsRefused(t *testing.T) {
	r := newRig(t, nil)
	other := feedtest.New(t, start)
	other.Release("0.2.0")
	srv := other.Serve()
	stranger := &rig{feed: other, srv: srv, clock: r.clock, client: clientFor(t, r.feed.Root, srv.URL, r.clock)}
	stranger.refuse(t, updatefeed.State{}, updatefeed.CodeSignatureInvalid)

	r.feed.Write("2.root.json", other.SignRoot(2, start.Add(tufrepo.RootLifetime), other.RootKeys...))
	r.refuse(t, updatefeed.State{}, updatefeed.CodeSignatureInvalid)
}

func TestARootChainedFromTheEmbeddedRootIsFollowed(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	r.feed.Targets = newKey(t)
	root2 := r.feed.SignRoot(2, start.Add(tufrepo.RootLifetime), r.feed.RootKeys...)
	r.feed.Write("2.root.json", root2)
	r.feed.Root = root2
	r.feed.Release("0.3.0")
	second, err := r.refresh(t, first.State)
	require.NoError(t, err)
	assert.Equal(t, int64(2), second.State.RootVersion)
	assert.Equal(t, root2, second.State.Root)
	assert.Contains(t, second.Targets, "v0.3.0/dhow-release.json")
	again, err := r.refresh(t, second.State)
	require.NoError(t, err)
	assert.True(t, again.Unchanged)
}

func TestARootWithTheWrongVersionIsRefused(t *testing.T) {
	r := newRig(t, nil)
	r.feed.Write("2.root.json", r.feed.SignRoot(3, start.Add(tufrepo.RootLifetime), r.feed.RootKeys...))
	r.refuse(t, updatefeed.State{}, updatefeed.CodeRollback)
}

func TestFlippingAByteBreaksVerification(t *testing.T) {
	r := newRig(t, nil)
	good, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	for _, name := range []string{"1.snapshot.json", "1.targets.json"} {
		original := r.feed.Read(name)
		for i := 0; i < len(original); i += 23 {
			broken := bytes.Clone(original)
			broken[i] ^= 0x01
			r.feed.Write(name, broken)
			result, err := r.refresh(t, updatefeed.State{})
			require.Error(t, err, "%s byte %d", name, i)
			assert.Contains(t, []string{updatefeed.CodeSignatureInvalid, updatefeed.CodeMalformed}, updatefeed.Code(err))
			assert.Equal(t, updatefeed.Result{}, result)
		}
		r.feed.Write(name, original)
	}
	original := r.feed.Read(tufrepo.TimestampFile)
	index := bytes.Index(original, []byte(`"sig": "`)) + len(`"sig": "`) + 5
	broken := bytes.Clone(original)
	broken[index] = map[bool]byte{true: '1', false: '0'}[broken[index] == '0']
	r.feed.Write(tufrepo.TimestampFile, broken)
	r.refuse(t, updatefeed.State{}, updatefeed.CodeSignatureInvalid)
	r.feed.Write(tufrepo.TimestampFile, original)
	again, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	assert.Equal(t, good.State, again.State)

	asset := "v0.2.0/" + updatefeed.ReleaseTargetName
	pristine := r.feed.Asset(asset)
	for i := 0; i < len(pristine); i += 41 {
		body := bytes.Clone(pristine)
		body[i] ^= 0x01
		r.feed.SetAsset(asset, body)
		_, err := r.client.Release(context.Background(), "0.2.0", good.Targets)
		require.Error(t, err, "release byte %d", i)
		assert.Equal(t, updatefeed.CodeSignatureInvalid, updatefeed.Code(err))
	}
}

func TestAnOversizedFileIsRefused(t *testing.T) {
	big := bytes.Repeat([]byte("x"), updatefeed.MaxTimestampBytes+1)
	t.Run("announced by Content-Length", func(t *testing.T) {
		r := newRig(t, nil)
		r.feed.Write(tufrepo.TimestampFile, big)
		r.refuse(t, updatefeed.State{}, updatefeed.CodeTooLarge)
	})
	t.Run("streamed without a length", func(t *testing.T) {
		r := newRig(t, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if !strings.HasSuffix(req.URL.Path, "/"+tufrepo.TimestampFile) {
					next.ServeHTTP(w, req)
					return
				}
				w.(http.Flusher).Flush()
				_, _ = w.Write(big)
			})
		})
		r.refuse(t, updatefeed.State{}, updatefeed.CodeTooLarge)
	})
	t.Run("a snapshot longer than the timestamp says", func(t *testing.T) {
		r := newRig(t, nil)
		r.feed.Write("1.snapshot.json", append(r.feed.Read("1.snapshot.json"), bytes.Repeat([]byte(" "), 4096)...))
		r.refuse(t, updatefeed.State{}, updatefeed.CodeTooLarge)
	})
	t.Run("a release file over 64 KiB", func(t *testing.T) {
		r := newRig(t, nil)
		_, err := r.client.Release(context.Background(), "0.2.0", map[string]updatefeed.Target{
			"v0.2.0/dhow-release.json": {Length: updatefeed.MaxReleaseBytes + 1, Sha256: strings.Repeat("0", 64)},
		})
		assert.Equal(t, updatefeed.CodeTooLarge, updatefeed.Code(err))
	})
}

func TestRefusalCodesAreStableAndDistinct(t *testing.T) {
	codes := map[error]string{
		updatefeed.ErrUnreachable:      "FEED_UNREACHABLE",
		updatefeed.ErrSignatureInvalid: "FEED_SIGNATURE_INVALID",
		updatefeed.ErrExpired:          "FEED_EXPIRED",
		updatefeed.ErrRollback:         "FEED_ROLLBACK",
		updatefeed.ErrTooLarge:         "FEED_TOO_LARGE",
		updatefeed.ErrMalformed:        "FEED_MALFORMED",
	}
	seen := map[string]bool{}
	for err, want := range codes {
		assert.Equal(t, want, updatefeed.Code(err))
		assert.Equal(t, want, updatefeed.Code(errWrap{err}))
		seen[want] = true
	}
	assert.Len(t, seen, len(codes))
	assert.Empty(t, updatefeed.Code(nil))
}

type errWrap struct{ inner error }

func (e errWrap) Error() string { return "wrapped: " + e.inner.Error() }
func (e errWrap) Unwrap() error { return e.inner }

func TestAnUnavailableFeedIsUnreachableAndKeepsRetryAfter(t *testing.T) {
	r := newRig(t, func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", strconv.Itoa(10*24*3600))
			w.WriteHeader(http.StatusServiceUnavailable)
		})
	})
	r.refuse(t, updatefeed.State{}, updatefeed.CodeUnreachable)
	_, err := r.refresh(t, updatefeed.State{})
	assert.Equal(t, 24*time.Hour, updatefeed.RetryAfter(err))
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	r := newRig(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if strings.HasSuffix(req.URL.Path, "/"+tufrepo.TimestampFile) {
				http.Redirect(w, req, "/updates/elsewhere.json", http.StatusFound)
				return
			}
			if strings.HasPrefix(req.URL.Path, feedtest.TargetsPrefix) {
				http.Redirect(w, req, "http://evil.example/x", http.StatusFound)
				return
			}
			next.ServeHTTP(w, req)
		})
	})
	r.refuse(t, updatefeed.State{}, updatefeed.CodeUnreachable)
	_, err := r.client.Release(context.Background(), "0.2.0", map[string]updatefeed.Target{
		"v0.2.0/dhow-release.json": {Length: 10, Sha256: strings.Repeat("0", 64)},
	})
	assert.Equal(t, updatefeed.CodeUnreachable, updatefeed.Code(err))
}

func TestRequestsCarryNothingBeyondTheAllowedHeaders(t *testing.T) {
	r := newRig(t, nil)
	first, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	_, err = r.refresh(t, first.State)
	require.NoError(t, err)
	_, err = r.client.Release(context.Background(), "0.2.0", first.Targets)
	require.NoError(t, err)
	headers, paths := r.feed.Requests()
	require.NotEmpty(t, headers)
	allowed := map[string]bool{"User-Agent": true, "Accept-Encoding": true, "If-None-Match": true}
	for i, header := range headers {
		for name := range header {
			assert.True(t, allowed[name], "header %s was sent to %s", name, paths[i])
		}
		assert.Equal(t, "Dhow", header.Get("User-Agent"))
		assert.NotContains(t, paths[i], "?")
	}
}

func TestAClockFarFromTheServerIsReported(t *testing.T) {
	r := newRig(t, nil)
	*r.clock = start.Add(10 * time.Minute)
	result, err := r.refresh(t, updatefeed.State{})
	require.NoError(t, err)
	assert.True(t, result.ClockSkewed)
	assert.Greater(t, result.ClockSkew, updatefeed.MaxClockSkew)
}

func TestTheDefaultNetworkPolicyBlocksLoopback(t *testing.T) {
	feed := feedtest.New(t, start)
	feed.Release("0.2.0")
	srv := feed.Serve()
	meta, err := updatefeed.NewHTTPSource(srv.URL+feedtest.MetadataPrefix, updatefeed.MetadataClient(updatefeed.NetworkOptions{AllowHTTP: true}), true)
	require.NoError(t, err)
	client, err := updatefeed.New(updatefeed.Options{Root: feed.Root, Metadata: meta, Now: func() time.Time { return start }})
	require.NoError(t, err)
	_, err = client.Refresh(context.Background(), updatefeed.State{})
	assert.Equal(t, updatefeed.CodeUnreachable, updatefeed.Code(err))
	assert.Empty(t, headersOf(feed))
}

func headersOf(f *feedtest.Feed) []http.Header {
	headers, _ := f.Requests()
	return headers
}

func TestHTTPSourceRefusesPlainHTTPUnlessAllowed(t *testing.T) {
	_, err := updatefeed.NewHTTPSource("http://example.com/updates/", nil, false)
	assert.ErrorIs(t, err, updatefeed.ErrMalformed)
	_, err = updatefeed.NewHTTPSource("https://user:pass@example.com/updates/", nil, false)
	assert.ErrorIs(t, err, updatefeed.ErrMalformed)
	_, err = updatefeed.NewHTTPSource("https://example.com/updates/?x=1", nil, false)
	assert.ErrorIs(t, err, updatefeed.ErrMalformed)
	source, err := updatefeed.NewHTTPSource("https://example.com/updates", nil, false)
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/updates/", source.Base)
}

func TestTheEmbeddedRootIsValid(t *testing.T) {
	root := updatefeed.EmbeddedRoot()
	require.NotEmpty(t, root)
	meta, err := updatefeed.NewHTTPSource("https://example.com/updates/", nil, false)
	require.NoError(t, err)
	_, err = updatefeed.New(updatefeed.Options{Metadata: meta})
	require.NoError(t, err)
	_, err = updatefeed.IsTestRoot(root)
	require.NoError(t, err)
}

func TestBrokenRootsAreNotAccepted(t *testing.T) {
	meta, err := updatefeed.NewHTTPSource("https://example.com/updates/", nil, false)
	require.NoError(t, err)
	for name, root := range map[string][]byte{"garbage": []byte("nope"), "empty object": []byte("{}"), "unsigned": bytes.ReplaceAll(updatefeed.EmbeddedRoot(), []byte(`"sig": "`), []byte(`"sig": "00`))} {
		_, err := updatefeed.New(updatefeed.Options{Root: root, Metadata: meta})
		assert.Error(t, err, name)
	}
}

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	key, err := tufrepo.GenerateKey()
	require.NoError(t, err)
	return key
}
