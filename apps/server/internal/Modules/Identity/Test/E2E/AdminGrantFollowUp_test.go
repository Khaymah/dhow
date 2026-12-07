package e2e_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

func (w grantWorld) adminTeam(t *testing.T) string {
	t.Helper()
	res := w.owner.Do(apptest.Request{Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/teams"), Body: map[string]any{
		"Name": "Admin team", "Role": "admin", "CurrentFactor": apptest.PasswordFactor(w.password),
	}})
	require.Equal(t, http.StatusCreated, res.Status, string(res.Raw))
	var team teamView
	res.Decode(t, &team)
	return team.Id
}

func (w grantWorld) call(req apptest.Request, factor map[string]any, token bool) apptest.Response {
	if factor != nil {
		if body, ok := req.Body.(map[string]any); ok {
			body["CurrentFactor"] = factor
		}
	}
	if token {
		return w.env.Bearer(w.token, req)
	}
	return w.owner.Do(req)
}

func (w grantWorld) resend(id string, factor map[string]any, token bool) apptest.Response {
	return w.call(apptest.Request{
		Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/invitations/"+id+"/resend"), Body: map[string]any{},
	}, factor, token)
}

func (w grantWorld) addMember(team string, factor map[string]any, token bool) apptest.Response {
	return w.call(apptest.Request{
		Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/teams/"+team+"/members"), Body: map[string]any{"UserId": w.viewerID},
	}, factor, token)
}

func TestResendingAnAdminInvitationNeedsTheFactorAndASession(t *testing.T) {
	w := newGrantWorld(t)
	id := w.owner.MustInviteWith(w.org, "pending-admin@example.com", "admin", apptest.PasswordFactor(w.password)).Invitation.Id
	byToken := w.resend(id, apptest.PasswordFactor(w.password), true)
	assert.Equal(t, http.StatusForbidden, byToken.Status, string(byToken.Raw))
	assert.Equal(t, "SESSION_REQUIRED", errorCode(byToken))
	noFactor := w.resend(id, nil, false)
	assert.Equal(t, http.StatusUnprocessableEntity, noFactor.Status, string(noFactor.Raw))
	assert.Equal(t, "VALIDATION_FAILED", errorCode(noFactor))
	wrong := w.resend(id, apptest.PasswordFactor("not the password at all"), false)
	assert.Equal(t, http.StatusForbidden, wrong.Status, string(wrong.Raw))
	assert.Equal(t, "INVALID_CURRENT_FACTOR", errorCode(wrong))
	ok := w.resend(id, apptest.PasswordFactor(w.password), false)
	assert.Equal(t, http.StatusOK, ok.Status, string(ok.Raw))
}

func TestResendingALowerInvitationStillWorksWithATokenAndNoFactor(t *testing.T) {
	w := newGrantWorld(t)
	id := w.owner.MustInvite(w.org, "pending-dev@example.com", "developer").Invitation.Id
	res := w.resend(id, nil, true)
	assert.Equal(t, http.StatusOK, res.Status, string(res.Raw))
}

func TestAddingToATeamWithAnAdminBindingNeedsTheFactorAndASession(t *testing.T) {
	w := newGrantWorld(t)
	team := w.adminTeam(t)
	byToken := w.addMember(team, apptest.PasswordFactor(w.password), true)
	assert.Equal(t, http.StatusForbidden, byToken.Status, string(byToken.Raw))
	assert.Equal(t, "SESSION_REQUIRED", errorCode(byToken))
	noFactor := w.addMember(team, nil, false)
	assert.Equal(t, http.StatusUnprocessableEntity, noFactor.Status, string(noFactor.Raw))
	wrong := w.addMember(team, apptest.PasswordFactor("not the password at all"), false)
	assert.Equal(t, http.StatusForbidden, wrong.Status, string(wrong.Raw))
	assert.Equal(t, "INVALID_CURRENT_FACTOR", errorCode(wrong))
	ok := w.addMember(team, apptest.PasswordFactor(w.password), false)
	assert.Equal(t, http.StatusOK, ok.Status, string(ok.Raw))
}

func TestAddingToATeamWithOnlyLowerBindingsStillWorksWithATokenAndNoFactor(t *testing.T) {
	w := newGrantWorld(t)
	res := w.addMember(w.team, nil, true)
	assert.Equal(t, http.StatusOK, res.Status, string(res.Raw))
}

func TestBindingAdminToATeamThatAlreadyHasMembersNeedsTheFactor(t *testing.T) {
	w := newGrantWorld(t)
	require.Equal(t, http.StatusOK, w.addMember(w.team, nil, false).Status)
	res := w.owner.Do(apptest.Request{
		Method: http.MethodPatch, Path: apptest.OrgPath(w.org, "/teams/"+w.team+"/role-bindings/"+w.binding), Body: map[string]any{"Role": "admin"},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, res.Status, string(res.Raw))
	direct, bound := w.rolesOf(t)
	assert.Equal(t, "viewer", direct)
	assert.Equal(t, "viewer", bound)
}

func TestTheRoleOfAGrantIsReadStrictly(t *testing.T) {
	w := newGrantWorld(t)
	for _, role := range []string{"ADMIN", "Admin", " admin"} {
		for _, c := range w.calls() {
			res := w.session(c, role, apptest.PasswordFactor(w.password))
			assert.Equal(t, http.StatusUnprocessableEntity, res.Status, "%s %q: %s", c.name, role, res.Raw)
		}
	}
	direct, bound := w.rolesOf(t)
	assert.Equal(t, "viewer", direct)
	assert.Equal(t, "viewer", bound)
}

func TestRewritingAnAdminBindingAsAdminStaysGuarded(t *testing.T) {
	w := newGrantWorld(t)
	team := w.adminTeam(t)
	res := w.owner.Get(apptest.OrgPath(w.org, "/teams/"+team))
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	var detail teamView
	res.Decode(t, &detail)
	req := apptest.Request{
		Method: http.MethodPatch, Path: apptest.OrgPath(w.org, "/teams/"+team+"/role-bindings/"+detail.Bindings[0].Id),
		Body: map[string]any{"Role": "admin"},
	}
	refused := w.call(req, nil, false)
	assert.Equal(t, http.StatusUnprocessableEntity, refused.Status, string(refused.Raw))
	byToken := w.call(req, apptest.PasswordFactor(w.password), true)
	assert.Equal(t, "SESSION_REQUIRED", errorCode(byToken))
	ok := w.call(req, apptest.PasswordFactor(w.password), false)
	assert.Equal(t, http.StatusOK, ok.Status, string(ok.Raw))
}

func TestDemotingAnAdminStillWorksWithATokenAndNoFactor(t *testing.T) {
	w := newGrantWorld(t)
	role := w.calls()[1]
	require.Equal(t, http.StatusOK, w.session(role, "admin", apptest.PasswordFactor(w.password)).Status)
	res := w.bearer(role, "developer", nil)
	assert.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	direct, _ := w.rolesOf(t)
	assert.Equal(t, "developer", direct)
}

func TestATotpCodeAndARecoveryCodeConfirmAnAdminGrantAndTheCodeIsSpent(t *testing.T) {
	env := apptest.New(t)
	owner, d := env.SetupAndLogin()
	org := env.OrganizationID(d.OrgSlug)
	enrollment := owner.EnableTotp(apptest.PasswordFactor(d.Password))
	invite := func(email string, factor map[string]any) apptest.Response {
		return owner.InviteWith(org, email, "admin", factor).Response
	}
	env.Clock.Advance(totpStep)
	byTotp := invite("totp@example.com", apptest.CodeFactor("totp", env.TotpCode(enrollment.Secret, 0)))
	assert.Equal(t, http.StatusCreated, byTotp.Status, string(byTotp.Raw))
	code := enrollment.RecoveryCodes[0]
	byCode := invite("code@example.com", apptest.CodeFactor("recovery_code", code))
	assert.Equal(t, http.StatusCreated, byCode.Status, string(byCode.Raw))
	replay := invite("replay@example.com", apptest.CodeFactor("recovery_code", code))
	assert.Equal(t, http.StatusForbidden, replay.Status, string(replay.Raw))
	assert.Equal(t, "INVALID_CURRENT_FACTOR", errorCode(replay))
	byPassword := invite("password@example.com", apptest.PasswordFactor(d.Password))
	assert.Equal(t, http.StatusForbidden, byPassword.Status, "a password is not accepted once a second factor exists: %s", byPassword.Raw)
}
