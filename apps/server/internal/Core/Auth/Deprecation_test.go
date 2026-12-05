package auth_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	middleware "github.com/Khaymah/dhow/apps/server/internal/Core/Middleware"
	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
)

type fakeTokenResolver struct {
	token auth.ResolvedToken
}

func (f fakeTokenResolver) ResolveToken(context.Context, []byte, time.Time) (auth.ResolvedToken, error) {
	return f.token, nil
}

type deprecationFixture struct {
	handler http.Handler
	bearer  string
	org     uuid.UUID
	tokenID uuid.UUID
	used    *[]middleware.DeprecatedOperation
	clock   *time.Time
}

func newDeprecationFixture(t *testing.T) deprecationFixture {
	t.Helper()
	secret := []byte("0123456789abcdef0123456789abcdef")
	apiTokens, err := auth.NewAPITokens(secret)
	require.NoError(t, err)
	bearer, _, err := apiTokens.New()
	require.NoError(t, err)
	org, tokenID := uuid.New(), uuid.New()
	u, err := url.Parse(origin)
	require.NoError(t, err)
	clock := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	used := &[]middleware.DeprecatedOperation{}
	deprecations := middleware.NewDeprecations([]middleware.DeprecatedOperation{{
		Method: http.MethodGet, Path: "/organizations/{id}", DeprecatedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Sunset: time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), Link: "https://docs.example.com/upgrades",
	}}, func(_ context.Context, op middleware.DeprecatedOperation) { *used = append(*used, op) }, func() time.Time { return clock })
	guard := auth.NewGuard(auth.GuardOptions{
		Resolver: fakeResolver{sessions: map[string]auth.Resolved{}}, CSRF: auth.NewCSRF(secret), PublicURL: u, Log: slog.New(slog.DiscardHandler),
		APITokens: apiTokens, Deprecations: deprecations,
		Tokens: fakeTokenResolver{token: auth.ResolvedToken{
			TokenID: tokenID, UserID: uuid.New(), OrganizationID: org, Role: policy.RoleViewer, Scopes: []policy.Action{policy.OrgRead},
			ExpiresAt: clock.Add(time.Hour),
		}},
	})
	table := policy.NewTable(
		policy.Organization(http.MethodGet, "/organizations/{id}", policy.OrgRead, "id").AllowTokens(),
		policy.Organization(http.MethodGet, "/organizations/{id}/members", policy.MemberRead, "id").AllowTokens(),
	)
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r := chi.NewRouter()
	r.Route(config.APIPrefix, func(api chi.Router) {
		api = api.With(guard.Middleware(table))
		api.Get("/organizations/{id}", ok)
		api.Get("/organizations/{id}/members", ok)
	})
	return deprecationFixture{handler: r, bearer: bearer, org: org, tokenID: tokenID, used: used, clock: &clock}
}

func (f deprecationFixture) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, config.APIPrefix+strings.ReplaceAll(path, "{id}", f.org.String()), http.NoBody)
	req.Header.Set("Authorization", "Bearer "+f.bearer)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func TestDeprecatedOperationAnswersWithTheThreeHeaders(t *testing.T) {
	f := newDeprecationFixture(t)
	rec := f.get("/organizations/{id}")
	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "@1793491200", rec.Header().Get("Deprecation"))
	assert.Equal(t, "Mon, 01 Mar 2027 00:00:00 GMT", rec.Header().Get("Sunset"))
	assert.Equal(t, `<https://docs.example.com/upgrades>; rel="deprecation"`, rec.Header().Get("Link"))
}

func TestOperationNotMarkedDeprecatedHasNoHeaders(t *testing.T) {
	f := newDeprecationFixture(t)
	rec := f.get("/organizations/{id}/members")
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Empty(t, rec.Header().Values("Deprecation"))
	assert.Empty(t, rec.Header().Values("Sunset"))
	assert.Empty(t, rec.Header().Values("Link"))
	assert.Empty(t, *f.used)
}

func TestDeprecatedUseByATokenIsCountedOncePerHour(t *testing.T) {
	f := newDeprecationFixture(t)
	for range 3 {
		require.Equal(t, http.StatusNoContent, f.get("/organizations/{id}").Code)
	}
	assert.Len(t, *f.used, 1)
	assert.Equal(t, "GET /organizations/{id}", (*f.used)[0].Key())
	*f.clock = f.clock.Add(61 * time.Minute)
	require.Equal(t, http.StatusNoContent, f.get("/organizations/{id}").Code)
	assert.Len(t, *f.used, 2)
}
