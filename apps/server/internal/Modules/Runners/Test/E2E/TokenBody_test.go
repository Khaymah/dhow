package e2e_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

func TestATokenWithoutAFactorInTheBodyIsStillSessionRequired(t *testing.T) {
	w := newWorld(t)
	token := w.env.SeedAPIToken(uuid.MustParse(w.owner.UserID), w.org, "runner.manage", "org.read")
	res := w.env.Bearer(token.Value, apptest.Request{
		Method: http.MethodPost, Path: w.path("/runner-registration-tokens"), Body: map[string]any{"Labels": []string{"pool=a"}},
	})
	assert.Equal(t, http.StatusForbidden, res.Status, string(res.Raw))
	require.NotNil(t, res.Error, string(res.Raw))
	assert.Equal(t, "SESSION_REQUIRED", res.Error.Code)
	assert.Zero(t, w.tokenCount(t))
}
