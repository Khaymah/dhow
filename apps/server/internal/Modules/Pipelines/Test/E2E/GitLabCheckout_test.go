package e2e_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	triggers "github.com/Khaymah/dhow/apps/server/internal/Core/Triggers"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
	"github.com/Khaymah/dhow/internal/runnersig"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

func (g gitWorld) makeGitLab(t *testing.T, apiToken string) {
	t.Helper()
	col, err := g.env.Wired.Values.Column(sources.GitLabAPITokenSpec())
	require.NoError(t, err)
	sealed, err := col.SealIn(context.Background(), sqlc.New(g.env.Pool), keys.ProjectOwner(g.project), []byte("gitlab-token:"+g.repo.ID.String()), []byte(apiToken))
	require.NoError(t, err)
	var connection uuid.UUID
	require.NoError(t, g.env.Pool.QueryRow(context.Background(),
		`INSERT INTO "GitConnections" ("OrganizationId", "Provider", "BaseUrl", "CreatedByUserId") VALUES ($1, 'gitlab', 'https://gitlab.example.test', $2) RETURNING "Id"`,
		g.org, uuid.MustParse(g.owner.UserID)).Scan(&connection))
	_, err = g.env.Pool.Exec(context.Background(),
		`UPDATE "Repositories" SET "Provider" = 'gitlab', "ConnectionId" = $4, "SetupMode" = 'oauth', "ApiTokenSealed" = $1, "ApiTokenExpiresAt" = $2, "ExternalId" = '77' WHERE "Id" = $3`,
		sealed, time.Now().Add(300*24*time.Hour), g.repo.ID, connection)
	require.NoError(t, err)
}

func TestAGitLabRunChecksOutWithTheDeployKeyAndNoGitLabTokenReachesAJobOrBundle(t *testing.T) {
	g := newGitWorld(t)
	apiToken := "glpat-" + strings.Repeat("p", 20) + "-project-token"
	userToken := "glpat-" + strings.Repeat("u", 20) + "-user-token"
	g.makeGitLab(t, apiToken)
	sha := apptest.DiscoveryCommit(pipeline(outputsPipeline)).Sha
	tr := g.trigger(triggers.EventPush, "refs/heads/main", sha)
	tr.Provider = "gitlab"
	run := g.env.Deliver(tr).RunID
	g.env.StartRuns()
	discovery := g.env.RunJobs(run)["dhow.discovery"]
	require.Equal(t, "active", discovery.State, "a gitlab repository is discovered with the deploy key, like a generic one")
	g.assertCheckout(t, *discovery.Job, "refs/heads/main", sha)

	_, ok := g.runner.Discover(pipeline(outputsPipeline))
	require.True(t, ok)
	g.env.StartRuns()
	build := g.env.RunJobs(run)["build"]
	require.Equal(t, "active", build.State)
	g.assertCheckout(t, *build.Job, "refs/heads/main", sha)

	lease := g.runner.MustLease(0)
	start, err := g.runner.Start(lease)
	require.NoError(t, err)
	sealed := start.GetSecrets()
	require.NotNil(t, sealed)
	aad := runnersig.SecretsAAD(lease.Grant.GetLeaseId(), lease.Grant.GetFencingToken(), lease.Grant.GetAttemptId(), g.runner.RunnerID)
	plain, err := runnersig.OpenSecrets(g.runner.Identity.Encryption, sealed.GetEnc(), aad, sealed.GetCiphertext())
	require.NoError(t, err)
	var bundle runnerv1.SecretBundle
	require.NoError(t, proto.Unmarshal(plain, &bundle))
	require.Len(t, bundle.GetSecrets(), 1, "the deploy key is the only secret of a checkout")
	assert.Equal(t, "dhow.git.checkout", bundle.GetSecrets()[0].GetName())
	assert.Equal(t, g.repo.PrivateKey, bundle.GetSecrets()[0].GetValue())
	for _, forbidden := range []string{apiToken, userToken} {
		assert.NotContains(t, string(plain), forbidden, "the opened bundle holds no gitlab token")
	}

	for _, forbidden := range []string{apiToken, userToken} {
		for _, query := range keyQueries() {
			assert.Zero(t, g.env.CountRows(query, forbidden), "a gitlab token appears: %s", query)
		}
		assert.Zero(t, g.env.CountRows(`SELECT count(*) FROM "Jobs" WHERE position($1 in "Spec"::text) > 0`, forbidden))
		assert.NotContains(t, g.env.Logs.String(), forbidden)
	}
	g.assertNoKey(t)
}
