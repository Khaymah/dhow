package integration_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	runnerauth "github.com/Khaymah/dhow/apps/server/internal/Core/RunnerAuth"
)

func registerFrom(env *apptest.Env, remote, token string) error {
	_, err := env.RunnerClient(apptest.RunnerClientOptions{Remote: remote}).Registration.Register(context.Background(),
		connect.NewRequest(apptest.NewRunnerIdentity(env.T).RegisterRequest(token)))
	return err
}

func TestRegistrationIsThrottledPerAddress(t *testing.T) {
	env := apptest.New(t)
	owner, d := env.SetupAndLogin()
	token, _ := env.CreateRegistrationToken(owner, env.OrganizationID(d.OrgSlug), apptest.RegistrationTokenSpec{MaxUses: 3})
	attacker := "192.0.2.66:1000"
	for i := range config.RunnerRegisterFreeAttempts {
		err := registerFrom(env, attacker, "dhow_rrt_guess")
		var ce *connect.Error
		require.ErrorAs(t, err, &ce, "attempt %d", i)
		assert.Equal(t, "INVALID_REGISTRATION_TOKEN", ce.Message())
		if i < config.RunnerRegisterFreeAttempts-1 {
			assert.Empty(t, ce.Meta().Get(runnerauth.RetryAfterHeader), "attempt %d", i)
		}
	}
	err := registerFrom(env, attacker, token)
	var ce *connect.Error
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, "INVALID_REGISTRATION_TOKEN", ce.Message(), "a locked address gets the same generic error, even with a good token")
	retry, convErr := strconv.Atoi(ce.Meta().Get(runnerauth.RetryAfterHeader))
	require.NoError(t, convErr)
	assert.Positive(t, retry)

	assert.NoError(t, registerFrom(env, "192.0.2.67:1000", token), "other addresses are not affected")
	env.Clock.Advance(config.ThrottleBaseLock + time.Second)
	assert.NoError(t, registerFrom(env, attacker, token), "the lock expires")
}

func TestSuccessfulRegistrationsDoNotAccumulate(t *testing.T) {
	env := apptest.New(t)
	owner, d := env.SetupAndLogin()
	token, _ := env.CreateRegistrationToken(owner, env.OrganizationID(d.OrgSlug), apptest.RegistrationTokenSpec{MaxUses: 50})
	for i := range 30 {
		require.NoError(t, registerFrom(env, "192.0.2.10:1000", token), "registration %d from a fleet behind one address", i)
	}
}
