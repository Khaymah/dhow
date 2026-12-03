package e2e_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

type grantWorld struct {
	env      *apptest.Env
	owner    *apptest.Client
	org      uuid.UUID
	password string
	token    string
	viewerID string
	team     string
	binding  string
}

func newGrantWorld(t *testing.T) grantWorld {
	t.Helper()
	env := apptest.New(t)
	owner, d := env.SetupAndLogin()
	org := env.OrganizationID(d.OrgSlug)
	_, viewerID := env.SignedIn(org, "viewer@example.com", "viewer")
	token := env.SeedAPIToken(uuid.MustParse(owner.UserID), org, "member.manage", "org.read")
	team := createTeam(t, owner, org, "Builders", "")
	bound := owner.Do(apptest.Request{
		Method: http.MethodPost, Path: apptest.OrgPath(org, "/teams/"+team+"/role-bindings"),
		Body: map[string]any{"Scope": "org", "Role": "viewer"},
	})
	require.Equal(t, http.StatusCreated, bound.Status, string(bound.Raw))
	var change struct{ Team teamView }
	bound.Decode(t, &change)
	return grantWorld{
		env: env, owner: owner, org: org, password: d.Password, token: token.Value, viewerID: viewerID.String(),
		team: team, binding: change.Team.Bindings[0].Id,
	}
}

type grantCall struct {
	name   string
	method string
	path   string
	body   func(role string, factor map[string]any) map[string]any
}

func (w grantWorld) calls() []grantCall {
	withFactor := func(body map[string]any, factor map[string]any) map[string]any {
		if factor != nil {
			body["CurrentFactor"] = factor
		}
		return body
	}
	n := 0
	return []grantCall{
		{"invitation", http.MethodPost, apptest.OrgPath(w.org, "/invitations"), func(role string, f map[string]any) map[string]any {
			n++
			return withFactor(map[string]any{"Email": "new" + string(rune('a'+n)) + "@example.com", "Role": role}, f)
		}},
		{"role change", http.MethodPatch, apptest.OrgPath(w.org, "/members/"+w.viewerID), func(role string, f map[string]any) map[string]any {
			return withFactor(map[string]any{"Role": role}, f)
		}},
		{"binding", http.MethodPatch, apptest.OrgPath(w.org, "/teams/"+w.team+"/role-bindings/"+w.binding), func(role string, f map[string]any) map[string]any {
			return withFactor(map[string]any{"Role": role}, f)
		}},
		{"new binding", http.MethodPost, apptest.OrgPath(w.org, "/teams/"+w.team+"/role-bindings"), func(role string, f map[string]any) map[string]any {
			return withFactor(map[string]any{"Scope": "org", "Role": role}, f)
		}},
		{"team with a role", http.MethodPost, apptest.OrgPath(w.org, "/teams"), func(role string, f map[string]any) map[string]any {
			n++
			return withFactor(map[string]any{"Name": "Team " + string(rune('a'+n)), "Role": role}, f)
		}},
	}
}

func (w grantWorld) session(c grantCall, role string, factor map[string]any) apptest.Response {
	return w.owner.Do(apptest.Request{Method: c.method, Path: c.path, Body: c.body(role, factor)})
}

func (w grantWorld) bearer(c grantCall, role string, factor map[string]any) apptest.Response {
	return w.env.Bearer(w.token, apptest.Request{Method: c.method, Path: c.path, Body: c.body(role, factor)})
}

func (w grantWorld) rolesOf(t *testing.T) (string, string) {
	t.Helper()
	var direct, bound string
	require.NoError(t, w.env.Pool.QueryRow(t.Context(), `SELECT "Role" FROM "Memberships" WHERE "UserId" = $1`, w.viewerID).Scan(&direct))
	require.NoError(t, w.env.Pool.QueryRow(t.Context(), `SELECT "Role" FROM "RoleBindings" WHERE "Id" = $1`, w.binding).Scan(&bound))
	return direct, bound
}

func TestGrantingAdminWithoutTheCurrentFactorIsRefused(t *testing.T) {
	w := newGrantWorld(t)
	for _, c := range w.calls() {
		t.Run(c.name, func(t *testing.T) {
			res := w.session(c, "admin", nil)
			assert.Equal(t, http.StatusUnprocessableEntity, res.Status, string(res.Raw))
			require.NotNil(t, res.Error, string(res.Raw))
			assert.Equal(t, "VALIDATION_FAILED", res.Error.Code)
		})
	}
	direct, bound := w.rolesOf(t)
	assert.Equal(t, "viewer", direct)
	assert.Equal(t, "viewer", bound)
	assert.Zero(t, w.env.AuditCount("identity.invitation.created"))
}

func TestGrantingAdminWithAWrongFactorIsRefusedAndThrottled(t *testing.T) {
	w := newGrantWorld(t)
	wrong := apptest.PasswordFactor("not the password at all")
	for _, c := range w.calls() {
		res := w.session(c, "admin", wrong)
		assert.Equal(t, http.StatusForbidden, res.Status, "%s: %s", c.name, res.Raw)
		require.NotNil(t, res.Error, string(res.Raw))
		assert.Equal(t, "INVALID_CURRENT_FACTOR", res.Error.Code, c.name)
	}
	for range config.AccountFreeAttempts {
		w.session(w.calls()[0], "admin", wrong)
	}
	locked := w.session(w.calls()[0], "admin", apptest.PasswordFactor(w.password))
	assert.Equal(t, http.StatusForbidden, locked.Status, "the right password is refused while locked: %s", locked.Raw)
	assert.NotEmpty(t, locked.Header.Get("Retry-After"))
	direct, bound := w.rolesOf(t)
	assert.Equal(t, "viewer", direct)
	assert.Equal(t, "viewer", bound)
}

func TestAnAPITokenCannotGrantAdmin(t *testing.T) {
	w := newGrantWorld(t)
	for _, c := range w.calls() {
		for _, factor := range []map[string]any{nil, apptest.PasswordFactor(w.password)} {
			res := w.bearer(c, "admin", factor)
			assert.Equal(t, http.StatusForbidden, res.Status, "%s: %s", c.name, res.Raw)
			require.NotNil(t, res.Error, string(res.Raw))
			assert.Equal(t, "SESSION_REQUIRED", res.Error.Code, c.name)
		}
	}
	direct, bound := w.rolesOf(t)
	assert.Equal(t, "viewer", direct)
	assert.Equal(t, "viewer", bound)
	assert.Zero(t, w.env.AuditCount("identity.invitation.created"))
}

func TestGrantingAdminWithTheCurrentFactorSucceeds(t *testing.T) {
	w := newGrantWorld(t)
	for _, c := range w.calls() {
		res := w.session(c, "admin", apptest.PasswordFactor(w.password))
		if c.name == "new binding" {
			assert.Equal(t, http.StatusConflict, res.Status, "the team already has its one binding: %s", res.Raw)
			continue
		}
		assert.Less(t, res.Status, http.StatusMultipleChoices, "%s: %s", c.name, res.Raw)
	}
	direct, bound := w.rolesOf(t)
	assert.Equal(t, "admin", direct)
	assert.Equal(t, "admin", bound)
}

func TestLowerRolesStillWorkWithAnAPITokenAndNoFactor(t *testing.T) {
	w := newGrantWorld(t)
	for _, c := range w.calls() {
		res := w.bearer(c, "developer", nil)
		if c.name == "new binding" {
			assert.Equal(t, http.StatusConflict, res.Status, "the team already has its one binding: %s", res.Raw)
			continue
		}
		assert.Less(t, res.Status, http.StatusMultipleChoices, "%s: %s", c.name, res.Raw)
	}
	direct, bound := w.rolesOf(t)
	assert.Equal(t, "developer", direct)
	assert.Equal(t, "developer", bound)
}
