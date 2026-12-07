package integration_test

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	runnerauth "github.com/Khaymah/dhow/apps/server/internal/Core/RunnerAuth"
	dbtest "github.com/Khaymah/dhow/apps/server/internal/Database/Testing"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

const (
	sharedNAT       = "192.0.2.90:1000"
	signatureLength = 64
	unknownFlood    = 200
	otherNAT        = "192.0.2.91:1000"
	unrelatedRows   = 50000
	maxStatements   = 8
)

type fleet struct {
	env      *apptest.Env
	ids      []*apptest.RunnerIdentity
	runnerID []string
}

func newFleet(t *testing.T, env *apptest.Env, size int) fleet {
	t.Helper()
	owner, d := env.SetupAndLogin()
	token, _ := env.CreateRegistrationToken(owner, env.OrganizationID(d.OrgSlug), apptest.RegistrationTokenSpec{MaxUses: size})
	f := fleet{env: env}
	for range size {
		id, reg := env.RegisterRunner(token)
		f.ids = append(f.ids, id)
		f.runnerID = append(f.runnerID, reg.GetRunnerId())
	}
	return f
}

func (f fleet) client(remote string) *apptest.RunnerClient {
	return f.env.RunnerClient(apptest.RunnerClientOptions{Remote: remote})
}

func challengeOf(t *testing.T, rc *apptest.RunnerClient, runnerID string) *runnerv1.IssuedChallenge {
	t.Helper()
	res, err := rc.Auth.Challenge(context.Background(), connect.NewRequest(&runnerv1.ChallengeRequest{Runner: &runnerv1.RunnerRef{RunnerId: runnerID}}))
	require.NoError(t, err)
	return res.Msg.GetChallenge()
}

func authenticateWith(rc *apptest.RunnerClient, runnerID string, ch *runnerv1.IssuedChallenge, signature []byte) error {
	_, err := rc.Auth.Authenticate(context.Background(), connect.NewRequest(&runnerv1.AuthenticateRequest{
		Runner: &runnerv1.RunnerRef{RunnerId: runnerID}, Challenge: ch, Signature: signature,
	}))
	return err
}

func wrongProof(t *testing.T, rc *apptest.RunnerClient, runnerID string, forger *apptest.RunnerIdentity) error {
	t.Helper()
	ch := challengeOf(t, rc, runnerID)
	return authenticateWith(rc, runnerID, ch, forger.Sign(ch))
}

func noProof(rc *apptest.RunnerClient, runnerID string) error {
	return authenticateWith(rc, runnerID, nil, nil)
}

func retryAfter(t *testing.T, err error) string {
	t.Helper()
	require.Error(t, err)
	var ce *connect.Error
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, "INVALID_RUNNER_CREDENTIALS", ce.Message())
	assert.Equal(t, connect.CodeUnauthenticated, ce.Code())
	return ce.Meta().Get(runnerauth.RetryAfterHeader)
}

func throttleRows(t *testing.T, env *apptest.Env) int {
	t.Helper()
	var n int
	require.NoError(t, env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM "RunnerThrottles" WHERE "Key" LIKE 'authenticate:%'`).Scan(&n))
	return n
}

func TestBrokenRequestsFromOneAddressDoNotLockRunnersThatProveTheirSecret(t *testing.T) {
	env := apptest.New(t)
	f := newFleet(t, env, 2)
	forger := apptest.NewRunnerIdentity(t)
	attacker := f.client(sharedNAT)
	for range config.RunnerAuthFreeAttempts + 10 {
		retryAfter(t, noProof(attacker, f.runnerID[0]))
		retryAfter(t, noProof(attacker, f.runnerID[1]))
		retryAfter(t, noProof(attacker, uuid.NewString()))
		retryAfter(t, wrongProof(t, attacker, uuid.NewString(), forger))
		retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger))
		retryAfter(t, wrongProof(t, attacker, f.runnerID[1], forger))
	}
	for i := range f.ids {
		token, err := env.Authenticate(f.client(sharedNAT), f.ids[i], f.runnerID[i])
		require.NoError(t, err, "runner %d with a valid proof from the flooded address", i)
		assert.NotEmpty(t, token)
	}
}

func TestAWrongProofForOneRunnerDoesNotLockAnotherRunnerFromTheSameAddress(t *testing.T) {
	env := apptest.New(t)
	f := newFleet(t, env, 2)
	forger := apptest.NewRunnerIdentity(t)
	attacker := f.client(sharedNAT)
	var last string
	for range config.RunnerAuthFreeAttempts + 1 {
		last = retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger))
	}
	assert.NotEmpty(t, last, "runner A is limited for wrong proofs")
	assert.Empty(t, retryAfter(t, wrongProof(t, attacker, f.runnerID[1], forger)), "runner B is not limited by failures against runner A")
}

func TestWrongProofsAgainstOneRunnerAreLimitedAndTheLimitLifts(t *testing.T) {
	env := apptest.New(t)
	f := newFleet(t, env, 1)
	forger := apptest.NewRunnerIdentity(t)
	attacker := f.client(sharedNAT)
	for i := range config.RunnerAuthFreeAttempts - 1 {
		assert.Empty(t, retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger)), "attempt %d", i)
	}
	retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger))
	wait, err := strconv.Atoi(retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger)))
	require.NoError(t, err)
	assert.Positive(t, wait)

	env.Clock.Advance(config.ThrottleBaseLock + time.Second)
	retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger))
	assert.NotEmpty(t, retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger)), "the lock after an expired lock is longer, and applies again at once")

	env.Clock.Advance(config.ThrottleResetAfter + config.ThrottleMaxLock)
	assert.Empty(t, retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger)), "an idle hour lifts the limit")
}

func TestAValidProofSucceedsWhileItsRunnerIsLockedAndClearsTheCount(t *testing.T) {
	env := apptest.New(t)
	f := newFleet(t, env, 1)
	forger := apptest.NewRunnerIdentity(t)
	attacker := f.client(sharedNAT)
	for range config.RunnerAuthFreeAttempts + 1 {
		retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger))
	}
	require.NotEmpty(t, retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger)))
	_, err := env.Authenticate(f.client(sharedNAT), f.ids[0], f.runnerID[0])
	require.NoError(t, err)
	for i := range config.RunnerAuthFreeAttempts - 1 {
		assert.Empty(t, retryAfter(t, wrongProof(t, attacker, f.runnerID[0], forger)), "attempt %d after the success", i)
	}
}

func TestManyValidRunnersFromOneAddressStartTogether(t *testing.T) {
	env := apptest.New(t)
	const size = 45
	f := newFleet(t, env, size)
	errs := make([]error, size)
	var wg sync.WaitGroup
	for i := range size {
		wg.Go(func() {
			_, errs[i] = env.Authenticate(f.client(sharedNAT), f.ids[i], f.runnerID[i])
		})
	}
	wg.Wait()
	for i, err := range errs {
		assert.NoError(t, err, "runner %d of %d", i, size)
	}
	assert.Equal(t, 0, throttleRows(t, env), "valid runners leave no throttle rows")
}

func TestFloodOfUnknownRunnerIdsKeepsTheCounterTableSmall(t *testing.T) {
	env := apptest.New(t)
	f := newFleet(t, env, 1)
	attacker := f.client(sharedNAT)
	for range unknownFlood {
		unknown := uuid.NewString()
		retryAfter(t, noProof(attacker, unknown))
		retryAfter(t, authenticateWith(attacker, unknown, challengeOf(t, attacker, unknown), make([]byte, signatureLength)))
	}
	assert.Equal(t, 1, throttleRows(t, env), "unknown ids share one per-address counter")
}

func TestThePerAddressCeilingAnswersQuicklyAndNeverBlocksAValidProof(t *testing.T) {
	env := apptest.New(t)
	f := newFleet(t, env, 1)
	attacker := f.client(sharedNAT)
	for range config.RunnerAuthAddressFreeAttempts {
		retryAfter(t, noProof(attacker, f.runnerID[0]))
	}
	assert.NotEmpty(t, retryAfter(t, noProof(attacker, f.runnerID[0])), "a failure before the proof is answered with Retry-After at the ceiling")
	assert.NotEmpty(t, retryAfter(t, noProof(attacker, uuid.NewString())))
	assert.Empty(t, retryAfter(t, noProof(f.client(otherNAT), f.runnerID[0])), "another address has its own ceiling")
	_, err := env.Authenticate(f.client(sharedNAT), f.ids[0], f.runnerID[0])
	assert.NoError(t, err, "a valid proof from the locked address succeeds")
}

func TestFailuresCountPerRunnerAcrossAddressesAndNeverPerAddressForOthers(t *testing.T) {
	env := apptest.New(t)
	f := newFleet(t, env, 2)
	forger := apptest.NewRunnerIdentity(t)
	x, y := f.client(sharedNAT), f.client(otherNAT)
	for range config.RunnerAuthFreeAttempts + 1 {
		retryAfter(t, wrongProof(t, x, f.runnerID[0], forger))
	}
	assert.NotEmpty(t, retryAfter(t, wrongProof(t, y, f.runnerID[0], forger)), "a wrong proof for runner A from Y shares the counter of runner A")
	assert.Empty(t, retryAfter(t, wrongProof(t, y, f.runnerID[1], forger)), "a wrong proof for runner B from Y is not affected by failures against A")
	assert.Empty(t, retryAfter(t, noProof(y, f.runnerID[1])), "a failure before the proof from Y is not affected by failures from X")
	_, err := env.Authenticate(y, f.ids[0], f.runnerID[0])
	assert.NoError(t, err)
}

type statementCounter struct {
	on atomic.Bool
	n  atomic.Int64
}

func (c *statementCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if c.on.Load() {
		c.n.Add(1)
	}
	return ctx
}

func (c *statementCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *statementCounter) count(run func()) int64 {
	c.n.Store(0)
	c.on.Store(true)
	run()
	c.on.Store(false)
	return c.n.Load()
}

func TestAFreshFailureRunsAFixedNumberOfStatementsWhateverTheTableHolds(t *testing.T) {
	counter := &statementCounter{}
	env := apptest.NewWithPool(t, dbtest.NewTracedPool(t, counter))
	f := newFleet(t, env, 1)
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO "RunnerThrottles" ("Key", "Failures", "LastFailureAt", "CreatedAt", "UpdatedAt")
		SELECT 'authenticate:ip:seed:' || gs::text, 1, now(), now(), now() FROM generate_series(1, $1::int) gs`, unrelatedRows)
	require.NoError(t, err)
	forger := apptest.NewRunnerIdentity(t)
	known, unknown := f.runnerID[0], uuid.NewString()
	knownCh, unknownCh := challengeOf(t, f.client(sharedNAT), known), challengeOf(t, f.client(sharedNAT), unknown)
	knownCount := counter.count(func() {
		retryAfter(t, authenticateWith(f.client(sharedNAT), known, knownCh, forger.Sign(knownCh)))
	})
	unknownCount := counter.count(func() {
		retryAfter(t, authenticateWith(f.client(otherNAT), unknown, unknownCh, forger.Sign(unknownCh)))
	})
	for range config.RunnerAuthFreeAttempts {
		retryAfter(t, wrongProof(t, f.client(sharedNAT), known, forger))
	}
	lockedCh := challengeOf(t, f.client(sharedNAT), known)
	lockedCount := counter.count(func() {
		require.NotEmpty(t, retryAfter(t, authenticateWith(f.client(sharedNAT), known, lockedCh, forger.Sign(lockedCh))))
	})
	t.Logf("statements: fresh known %d, fresh unknown %d, locked known %d", knownCount, unknownCount, lockedCount)
	assert.LessOrEqual(t, lockedCount, knownCount-1, "a locked failure writes nothing")
	assert.LessOrEqual(t, knownCount, int64(maxStatements), "statements for a fresh wrong proof")
	assert.Equal(t, knownCount, unknownCount, "an unknown id costs the same statements as a wrong proof")
}
