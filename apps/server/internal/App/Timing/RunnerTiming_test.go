//go:build timing

package timing_test

import (
	"context"
	mathrand "math/rand/v2"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

type runnerProbe struct {
	name   string
	runner func() string
}

func TestTimingRunnerAuthenticateDoesNotRevealWhetherARunnerExists(t *testing.T) {
	env := apptest.New(t)
	owner, d := env.SetupAndLogin()
	token, _ := env.CreateRegistrationToken(owner, env.OrganizationID(d.OrgSlug), apptest.RegistrationTokenSpec{})
	_, reg := env.RegisterRunner(token)
	forger := apptest.NewRunnerIdentity(t)
	probes := []runnerProbe{
		{name: "unknown runner", runner: uuid.NewString},
		{name: "known runner, wrong proof", runner: reg.GetRunnerId},
	}
	samples := make(map[string][]time.Duration, len(probes))
	order := []int{0, 1}
	for round := range warmup + rounds {
		env.Clock.Advance(config.ThrottleResetAfter + config.ThrottleMaxLock)
		mathrand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for _, i := range order {
			id := probes[i].runner()
			rc := env.RunnerClient(apptest.RunnerClientOptions{Remote: clientAddress(round, i)})
			res, err := rc.Auth.Challenge(context.Background(), connect.NewRequest(&runnerv1.ChallengeRequest{Runner: &runnerv1.RunnerRef{RunnerId: id}}))
			require.NoError(t, err)
			ch := res.Msg.GetChallenge()
			request := connect.NewRequest(&runnerv1.AuthenticateRequest{Runner: &runnerv1.RunnerRef{RunnerId: id}, Challenge: ch, Signature: forger.Sign(ch)})
			start := time.Now()
			_, err = rc.Auth.Authenticate(context.Background(), request)
			elapsed := time.Since(start)
			var ce *connect.Error
			require.ErrorAs(t, err, &ce, probes[i].name)
			require.Equal(t, "INVALID_RUNNER_CREDENTIALS", ce.Message(), probes[i].name)
			if round >= warmup {
				samples[probes[i].name] = append(samples[probes[i].name], elapsed)
			}
		}
	}
	got := make(map[string]stats, len(samples))
	for name, s := range samples {
		got[name] = summarize(s)
	}
	assertIndistinguishable(t, got, "unknown runner")
}
