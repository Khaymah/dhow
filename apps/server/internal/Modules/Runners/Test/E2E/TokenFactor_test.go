package e2e_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func (w world) createToken(body map[string]any) apptest.Response {
	return w.owner.Do(apptest.Request{Method: http.MethodPost, Path: w.path("/runner-registration-tokens"), Body: body})
}

func (w world) tokenCount(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, w.env.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM "RunnerRegistrationTokens" WHERE "OrganizationId" = $1`, w.org).Scan(&n))
	return n
}

func TestARegistrationTokenNeedsTheCurrentFactor(t *testing.T) {
	w := newWorld(t)
	res := w.createToken(map[string]any{"Labels": []string{"pool=a"}})
	assert.Equal(t, http.StatusForbidden, res.Status, string(res.Raw))
	require.NotNil(t, res.Error, string(res.Raw))
	assert.Equal(t, "INVALID_CURRENT_FACTOR", res.Error.Code)
	assert.Zero(t, w.tokenCount(t), "no token exists after a refused request")
}

func TestAWrongFactorIsRefusedAndCountedByTheThrottle(t *testing.T) {
	w := newWorld(t)
	wrong := apptest.PasswordFactor("not the password at all")
	for range config.AccountFreeAttempts {
		res := w.createToken(map[string]any{"CurrentFactor": wrong})
		require.Equal(t, http.StatusForbidden, res.Status, string(res.Raw))
		require.NotNil(t, res.Error)
		assert.Equal(t, "INVALID_CURRENT_FACTOR", res.Error.Code)
	}
	res := w.createToken(map[string]any{"CurrentFactor": w.factor()})
	assert.Equal(t, http.StatusForbidden, res.Status, "the right password is refused while the account is locked: %s", res.Raw)
	assert.NotEmpty(t, res.Header.Get("Retry-After"))
	assert.Zero(t, w.tokenCount(t))
}

func TestAnAPITokenCannotCreateARegistrationToken(t *testing.T) {
	w := newWorld(t)
	token := w.env.SeedAPIToken(uuid.MustParse(w.owner.UserID), w.org, "runner.manage", "org.read")
	res := w.env.Bearer(token.Value, apptest.Request{
		Method: http.MethodPost, Path: w.path("/runner-registration-tokens"), Body: map[string]any{"CurrentFactor": w.factor()},
	})
	assert.Equal(t, http.StatusForbidden, res.Status, string(res.Raw))
	require.NotNil(t, res.Error, string(res.Raw))
	assert.Equal(t, "SESSION_REQUIRED", res.Error.Code)
	assert.Zero(t, w.tokenCount(t))
}

func TestACorrectFactorCreatesARegistrationToken(t *testing.T) {
	w := newWorld(t)
	res := w.createToken(map[string]any{"Labels": []string{"pool=a"}, "CurrentFactor": w.factor()})
	require.Equal(t, http.StatusCreated, res.Status, string(res.Raw))
	assert.Equal(t, 1, w.tokenCount(t))
}
