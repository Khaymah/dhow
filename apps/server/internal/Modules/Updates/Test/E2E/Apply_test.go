package e2e_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
)

const totpStep = 30 * time.Second

type applyRig struct {
	*rig
	dir    string
	secret []byte
	fresh  func() map[string]any
}

func newApplyRig(t *testing.T) *applyRig {
	t.Helper()
	dir := t.TempDir()
	r := newRig(t, apptest.Options{UpdateHelper: updates.FileHelper{Dir: dir, TrustedUID: uint32(os.Getuid())}}, nil)
	enrollment := r.owner.EnableTotp(apptest.PasswordFactor(r.setup.Password))
	a := &applyRig{rig: r, dir: dir, secret: enrollment.Secret}
	a.beat()
	a.fresh = func() map[string]any {
		r.env.Clock.Advance(totpStep)
		return apptest.CodeFactor("totp", r.env.TotpCode(enrollment.Secret, 0))
	}
	r.check()
	return a
}

func (a *applyRig) apply(version string, factor map[string]any) apptest.Response {
	return a.owner.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/apply", Body: map[string]any{"Version": version, "CurrentFactor": factor}})
}

func (a *applyRig) beat() {
	a.t.Helper()
	require.NoError(a.t, os.WriteFile(filepath.Join(a.dir, "helper-ready"), []byte("ready\n"), 0o644))
}

func (a *applyRig) record(requestID string) {
	a.t.Helper()
	_, err := a.env.Pool.Exec(a.t.Context(), `INSERT INTO "UpdateHelperRequest" ("RequestId") VALUES ($1) ON CONFLICT DO NOTHING`, requestID)
	require.NoError(a.t, err)
}

func (a *applyRig) writeStatus(body string) {
	a.t.Helper()
	require.NoError(a.t, os.WriteFile(filepath.Join(a.dir, "status.json"), []byte(body), 0o644))
}

func (a *applyRig) requestFile() map[string]any {
	a.t.Helper()
	raw, err := os.ReadFile(filepath.Join(a.dir, "request.json"))
	require.NoError(a.t, err)
	var out map[string]any
	require.NoError(a.t, json.Unmarshal(raw, &out))
	return out
}

func TestTheOwnerAppliesTheVerifiedNewestVersionAndTheRequestIsWritten(t *testing.T) {
	a := newApplyRig(t)
	res := a.apply("0.2.0", a.fresh())
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	req := a.requestFile()
	assert.Equal(t, "user", req["Reason"])
	assert.Equal(t, "0.2.0", req["Version"])
	assert.EqualValues(t, 1, req["Schema"])
	_, err := uuid.Parse(req["RequestId"].(string))
	require.NoError(t, err)
	var recorded int
	require.NoError(t, a.env.Pool.QueryRow(t.Context(), `SELECT count(*) FROM "UpdateHelperRequest" WHERE "RequestId" = $1 AND NOT "IsDeleted"`, req["RequestId"]).Scan(&recorded))
	assert.Equal(t, 1, recorded)
	assert.Len(t, req, 5)
	notAfter, err := time.Parse(time.RFC3339, req["NotAfter"].(string))
	require.NoError(t, err)
	assert.Equal(t, a.clock.Now().UTC().Add(updates.RequestLifetime).Truncate(time.Second), notAfter)
	info, err := os.Stat(filepath.Join(a.dir, "request.json"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.Equal(t, 1, a.env.AuditCount("system.updates.apply_requested"))
	var s struct {
		Apply struct{ Mode, State, RollbackCommand string }
	}
	require.NoError(t, json.Unmarshal(res.Data, &s))
	assert.Equal(t, "native", s.Apply.Mode)
	assert.Equal(t, "pending", s.Apply.State)
	assert.Equal(t, "sudo dhow-server update rollback", s.Apply.RollbackCommand)
}

func TestASecondApplyWhileOneWaitsIsRefused(t *testing.T) {
	a := newApplyRig(t)
	require.Equal(t, http.StatusOK, a.apply("0.2.0", a.fresh()).Status)
	res := a.apply("0.2.0", a.fresh())
	assert.Equal(t, http.StatusConflict, res.Status)
	assert.Equal(t, "UPDATE_IN_PROGRESS", res.Error.Code)
	assert.Equal(t, 1, a.env.AuditCount("system.updates.apply_requested"))
}

func TestApplyWithoutAFreshSecondFactorWritesNothing(t *testing.T) {
	a := newApplyRig(t)
	res := a.apply("0.2.0", apptest.PasswordFactor("a wrong password for the owner"))
	assert.GreaterOrEqual(t, res.Status, http.StatusBadRequest)
	assert.NotEqual(t, http.StatusOK, res.Status)
	_, err := os.Stat(filepath.Join(a.dir, "request.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
	assert.Zero(t, a.env.AuditCount("system.updates.apply_requested"))
}

func TestApplyOfAVersionTheVerifiedFeedDoesNotListIsRefused(t *testing.T) {
	a := newApplyRig(t)
	for _, version := range []string{"9.9.9", "0.1.0", "0.2.1", "not-a-version"} {
		res := a.apply(version, a.fresh())
		assert.GreaterOrEqual(t, res.Status, http.StatusBadRequest, version)
		_, err := os.Stat(filepath.Join(a.dir, "request.json"))
		assert.ErrorIs(t, err, os.ErrNotExist, version)
	}
	assert.Equal(t, "UPDATE_NOT_AVAILABLE", a.apply("9.9.9", a.fresh()).Error.Code)
}

func TestApplyAfterTheSignedTimestampExpiredIsRefused(t *testing.T) {
	a := newApplyRig(t)
	_, err := a.env.Pool.Exec(t.Context(), `UPDATE "UpdateFeedState" SET "TimestampExpiresAt" = $1`, a.clock.Now().Add(-time.Hour))
	require.NoError(t, err)
	res := a.apply("0.2.0", a.fresh())
	assert.Equal(t, http.StatusConflict, res.Status, string(res.Raw))
	assert.Equal(t, "UPDATE_NOT_AVAILABLE", res.Error.Code)
}

func TestApplyWithNoHelperFolderIsUnavailableAndTheStatusSaysManual(t *testing.T) {
	r := newRig(t, apptest.Options{UpdateHelper: updates.FileHelper{Dir: filepath.Join(t.TempDir(), "missing")}}, nil)
	enrollment := r.owner.EnableTotp(apptest.PasswordFactor(r.setup.Password))
	r.check()
	r.env.Clock.Advance(totpStep)
	res := r.owner.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/apply", Body: map[string]any{
		"Version": "0.2.0", "CurrentFactor": apptest.CodeFactor("totp", r.env.TotpCode(enrollment.Secret, 0)),
	}})
	assert.Equal(t, http.StatusConflict, res.Status)
	assert.Equal(t, "UPDATE_APPLY_UNAVAILABLE", res.Error.Code)
	var s struct{ Apply struct{ Mode string } }
	get := r.owner.Get("/system/updates")
	get.Decode(t, &s)
	assert.Equal(t, "manual", s.Apply.Mode)
}

func TestOnlyTheInstanceOwnerThroughASessionAppliesAndTheRefusalWritesNothing(t *testing.T) {
	a := newApplyRig(t)
	org := a.env.OrganizationID(apptest.DefaultSetup().OrgSlug)
	body := map[string]any{"Version": "0.2.0", "CurrentFactor": apptest.PasswordFactor("a long password for anyone")}
	for _, role := range []string{"admin", "maintainer", "developer", "viewer"} {
		member := a.env.SeedSession(a.env.SeedUser(org, role+"-apply@example.com", "a long password for "+role, role))
		res := member.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/apply", Body: body})
		assert.Equal(t, http.StatusForbidden, res.Status, role)
	}
	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, a.env.Do(apptest.Request{Method: http.MethodPost, Path: "/system/updates/apply", Body: body}).Status)
	var owner uuid.UUID
	require.NoError(t, a.env.Pool.QueryRow(t.Context(), `SELECT "Id" FROM "Users" WHERE "IsInstanceOwner"`).Scan(&owner))
	token := a.env.SeedAPIToken(owner, org)
	res := a.env.Bearer(token.Value, apptest.Request{Method: http.MethodPost, Path: "/system/updates/apply", Body: body})
	assert.Contains(t, []int{http.StatusForbidden, http.StatusUnauthorized}, res.Status)
	_, err := os.Stat(filepath.Join(a.dir, "request.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
	assert.Zero(t, a.env.AuditCount("system.updates.apply_requested"))
}

func TestApplyIsRateLimitedPerOwner(t *testing.T) {
	a := newApplyRig(t)
	var last apptest.Response
	for range 8 {
		last = a.apply("9.9.9", apptest.PasswordFactor("not the owner password"))
	}
	assert.Equal(t, http.StatusTooManyRequests, last.Status, string(last.Raw))
}

const rolledBackID = "0198f0a2-0000-7000-8000-000000000001"

const rolledBackStatus = `{"Schema":1,"RequestId":"0198f0a2-0000-7000-8000-000000000001","Step":"rollback","Result":"rolled_back","Code":"HEALTH_CHECK_FAILED","Message":"","From":"0.1.0","To":"0.2.0","DatabaseRestored":false,"Commands":[],"StartedAt":"2026-12-04T10:00:00Z","FinishedAt":"2026-12-04T10:01:00Z"}`

func TestAHelperResultIsShownAndAuditedExactlyOnce(t *testing.T) {
	a := newApplyRig(t)
	a.record(rolledBackID)
	a.writeStatus(rolledBackStatus)
	var s struct {
		Apply struct{ State, Code, From, To string }
	}
	res := a.owner.Get("/system/updates")
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	res.Decode(t, &s)
	assert.Equal(t, "rolled_back", s.Apply.State)
	assert.Equal(t, "HEALTH_CHECK_FAILED", s.Apply.Code)
	assert.Equal(t, "0.2.0", s.Apply.To)
	require.NoError(t, a.env.Wired.Updates.Tick(t.Context()))
	require.NoError(t, a.env.Wired.Updates.Tick(t.Context()))
	assert.Equal(t, 1, a.env.AuditCount("system.updates.rolled_back"))
	var reason string
	require.NoError(t, a.env.Pool.QueryRow(t.Context(), `SELECT "Data"->>'Reason' FROM "AuditEvents" WHERE "Action" = 'system.updates.rolled_back'`).Scan(&reason))
	assert.Equal(t, "HEALTH_CHECK_FAILED", reason)
}

func TestAStatusFileThatBreaksTheSchemaIsIgnored(t *testing.T) {
	a := newApplyRig(t)
	for name, body := range map[string]string{
		"unknown field": `{"Schema":1,"RequestId":"x","Step":"swap","Result":"ok","Code":"","Message":"","From":"","To":"","DatabaseRestored":false,"Commands":[],"StartedAt":"2026-12-04T10:00:00Z","Extra":1}`,
		"bad result":    `{"Schema":1,"RequestId":"x","Step":"swap","Result":"done","Code":"","Message":"","From":"","To":"","DatabaseRestored":false,"Commands":[],"StartedAt":"2026-12-04T10:00:00Z"}`,
		"bad version":   `{"Schema":1,"RequestId":"x","Step":"swap","Result":"ok","Code":"","Message":"","From":"<script>","To":"","DatabaseRestored":false,"Commands":[],"StartedAt":"2026-12-04T10:00:00Z"}`,
		"not json":      `not json`,
	} {
		a.writeStatus(body)
		res := a.owner.Get("/system/updates")
		assert.Equal(t, http.StatusOK, res.Status, name)
		var s struct{ Apply struct{ State string } }
		res.Decode(t, &s)
		assert.Equal(t, "idle", s.Apply.State, name)
	}
	assert.Zero(t, a.env.AuditCount("system.updates.applied"))
}

func TestAnOversizedStatusFileIsIgnored(t *testing.T) {
	a := newApplyRig(t)
	a.writeStatus(string(make([]byte, 128<<10)))
	var s struct{ Apply struct{ State string } }
	res := a.owner.Get("/system/updates")
	require.Equal(t, http.StatusOK, res.Status)
	res.Decode(t, &s)
	assert.Equal(t, "idle", s.Apply.State)
}

func TestAStatusFileThatOthersCanWriteIsIgnored(t *testing.T) {
	a := newApplyRig(t)
	a.writeStatus(rolledBackStatus)
	require.NoError(t, os.Chmod(filepath.Join(a.dir, "status.json"), 0o666))
	var s struct{ Apply struct{ State string } }
	res := a.owner.Get("/system/updates")
	require.Equal(t, http.StatusOK, res.Status)
	res.Decode(t, &s)
	assert.Equal(t, "idle", s.Apply.State)
}

func TestAStatusFileThatIsASymlinkIsIgnored(t *testing.T) {
	a := newApplyRig(t)
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	require.NoError(t, os.WriteFile(target, []byte(rolledBackStatus), 0o644))
	require.NoError(t, os.Symlink(target, filepath.Join(a.dir, "status.json")))
	var s struct{ Apply struct{ State string } }
	res := a.owner.Get("/system/updates")
	require.Equal(t, http.StatusOK, res.Status)
	res.Decode(t, &s)
	assert.Equal(t, "idle", s.Apply.State)
}
