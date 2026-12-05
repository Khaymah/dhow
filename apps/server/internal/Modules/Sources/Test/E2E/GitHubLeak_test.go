package e2e_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
)

func (w ghWorld) dumpEverything(t *testing.T) map[string][]byte {
	t.Helper()
	ctx := t.Context()
	rows, err := w.env.Pool.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = current_schema() ORDER BY 1`)
	require.NoError(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	conn, err := w.env.Pool.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	out := map[string][]byte{}
	for _, table := range tables {
		var buf bytes.Buffer
		_, err := conn.Conn().PgConn().CopyTo(ctx, &buf, "COPY (SELECT * FROM "+pgx.Identifier{table}.Sanitize()+") TO STDOUT")
		require.NoError(t, err, table)
		out[table] = buf.Bytes()
	}
	out["server.log"] = []byte(w.env.Logs.String())
	return out
}

func TestNoGitHubSecretIsInAnyResponseTheDatabaseOrTheLogsButInTheSealedColumns(t *testing.T) {
	w := newGitHubWorld(t)
	responses := [][]byte{}
	keep := func(res apptest.Response) apptest.Response {
		responses = append(responses, res.Raw)
		return res
	}
	keep(w.owner.Get(instanceGitHub))
	_, m := w.startManifest(t)
	keep(w.finishManifest(w.owner, "good-code", stateOf(t, m.PostUrl)))
	keep(w.owner.Get(instanceGitHub))
	c := w.connect(t, "leak")
	keep(w.owner.Get(w.connectionsPath("")))
	keep(w.owner.Get(w.connectionsPath("/" + c.Id + "/repositories")))
	r := w.linkRepo(t, c)
	keep(w.owner.Get(w.repoPath()))

	repoID := uuid.MustParse(r.Id)
	cred, err := w.env.Wired.Sources.CheckoutCredential(t.Context(), w.org, w.project, repoID)
	require.NoError(t, err)
	require.NotEmpty(t, cred.Secret)
	require.Equal(t, http.StatusAccepted, w.deliver("push", "leak-1", pushBody("refs/heads/main", sha)).Status)
	w.fake.Set(func(f *fakeGitHub) { f.down = true })
	w.deliver("push", "leak-2", pushBody("refs/heads/main", headAfter))
	w.fake.Set(func(f *fakeGitHub) { f.down = false; f.widen = true })
	_, err = w.env.Wired.Sources.CheckoutCredential(t.Context(), w.org, w.project, repoID)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), string(cred.Secret))

	needles := map[string]string{
		"private key": strings.Split(w.fake.pem, "\n")[1], "webhook secret": w.fake.webhookSecret, "client secret": w.fake.clientSecret,
		"user token": "user-leak", "checkout token": string(cred.Secret),
	}
	w.fake.Set(func(f *fakeGitHub) {
		for token := range f.tokens {
			needles["installation token "+token[:12]] = token
		}
	})
	for _, bearer := range w.fake.AllBearers() {
		if strings.HasPrefix(bearer, "eyJ") {
			needles["app jwt "+bearer[len(bearer)-8:]] = bearer
		}
	}
	require.Greater(t, len(needles), 6)

	dump := w.dumpEverything(t)
	for name, needle := range needles {
		for table, data := range dump {
			assert.NotContains(t, string(data), needle, "%s must not be in %s", name, table)
		}
		for _, raw := range responses {
			assert.NotContains(t, string(raw), needle, "%s must not be in a response", name)
		}
	}
	assert.Equal(t, 1, w.env.CountRows(`SELECT count(*) FROM "GitHubApps" WHERE get_byte("PrivateKeySealed", 0) = 3 AND get_byte("WebhookSecretSealed", 0) = 3 AND get_byte("ClientSecretSealed", 0) = 3`))
}
