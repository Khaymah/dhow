package e2e_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	triggers "github.com/Khaymah/dhow/apps/server/internal/Core/Triggers"
)

const cacheKey = "deps-v1"

var withTags = strings.Replace(buildAndCheck, "  manual: {}\n", "  manual: {}\n  tag:\n    patterns: [\"v*\"]\n", 1)

func (w world) saveCache(t *testing.T, key string, data []byte) bool {
	t.Helper()
	g := w.next(t)
	hit, err := w.runner.LookupCache(g.Ref, key)
	require.NoError(t, err)
	require.False(t, hit.GetHit(), "the key is new")
	require.Equal(t, http.StatusCreated, w.runner.PutBlob(g.Ref, "cache", "", data).Status)
	stored, err := w.runner.CommitCache(g.Ref, key, data)
	require.NoError(t, err)
	w.succeed(t, g)
	w.drain(t)
	return stored
}

func (w world) scopes(t *testing.T) map[string]string {
	t.Helper()
	rows, err := w.env.Pool.Query(context.Background(), `SELECT "Scope", "Key" FROM "CacheEntries" WHERE NOT "IsDeleted"`)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var scope, key string
		require.NoError(t, rows.Scan(&scope, &key))
		out[scope] = key
	}
	return out
}

func TestTheCacheIsRestoredInTheNextRun(t *testing.T) {
	w := newWorld(t)
	data := []byte("node_modules archive")
	w.push(t, "refs/heads/main", shaA)
	assert.True(t, w.saveCache(t, cacheKey, data))
	assert.Equal(t, map[string]string{w.scope("branch:main"): cacheKey}, w.scopes(t))

	w.push(t, "refs/heads/main", shaB)
	g := w.next(t)
	hit, err := w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	require.True(t, hit.GetHit())
	assert.Equal(t, int64(len(data)), hit.GetSizeBytes())
	got := w.runner.GetBlob(g.Ref, hit.GetDigest(), hit.GetDownloadToken())
	require.Equal(t, http.StatusOK, got.Status, got.Code)
	assert.Equal(t, data, got.Body)
	stored, err := w.runner.CommitCache(g.Ref, cacheKey, []byte("something newer"))
	assert.Equal(t, "BLOB_NOT_FOUND", reason(err), "the blob must be uploaded first")
	assert.False(t, stored)
	require.Equal(t, http.StatusCreated, w.runner.PutBlob(g.Ref, "cache", "", []byte("something newer")).Status)
	stored, err = w.runner.CommitCache(g.Ref, cacheKey, []byte("something newer"))
	require.NoError(t, err)
	assert.False(t, stored, "an existing key is never replaced")
	assert.NotContains(t, w.env.Logs.String(), hit.GetDownloadToken())
}

func (w world) requireCacheRefused(t *testing.T, g *apptest.Grant, key string) {
	t.Helper()
	data := []byte("poison for " + key)
	put := w.runner.PutBlob(g.Ref, "cache", "", data)
	assert.Equal(t, http.StatusForbidden, put.Status)
	assert.Equal(t, "CACHE_READ_ONLY", put.Code)
	_, err := w.runner.CommitCache(g.Ref, key, data)
	assert.Equal(t, "CACHE_READ_ONLY", reason(err))
}

func TestABranchOtherThanTheDefaultReadsTheDefaultBranchAndNeverWrites(t *testing.T) {
	w := newWorld(t)
	w.push(t, "refs/heads/main", shaA)
	w.saveCache(t, cacheKey, []byte("main deps"))
	w.push(t, "refs/heads/feature/login", shaB)
	g := w.next(t)
	hit, err := w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	assert.True(t, hit.GetHit(), "a branch reads the default branch")
	w.requireCacheRefused(t, g, "deps-v2")
	assert.Equal(t, map[string]string{w.scope("branch:main"): cacheKey}, w.scopes(t))
}

func TestABranchNeverReadsAnEntryItsOwnScopeKeptBeforeTheRule(t *testing.T) {
	w := newWorld(t)
	w.push(t, "refs/heads/main", shaA)
	w.saveCache(t, cacheKey, []byte("main deps"))
	_, err := w.env.Pool.Exec(context.Background(), `UPDATE "CacheEntries" SET "Scope" = $1`, w.scope("branch:feature/old"))
	require.NoError(t, err)
	w.push(t, "refs/heads/feature/old", shaB)
	g := w.next(t)
	hit, err := w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	assert.False(t, hit.GetHit(), "only the default branch is restored")
}

func TestATagRunReadsTheDefaultBranchAndNeverWrites(t *testing.T) {
	w := newWorld(t)
	w.push(t, "refs/heads/main", shaA)
	w.saveCache(t, cacheKey, []byte("main deps"))
	w.defs.Put(shaB, pipeline(withTags))
	got := w.env.Deliver(triggers.Trigger{
		OrganizationID: w.org, ProjectID: w.project, RepositoryID: w.repo, DeliveryID: uuid.New(), Provider: "generic",
		Event: triggers.EventTag, Ref: "refs/tags/v1.0.0", Sha: shaB, Actor: "sara",
	})
	require.True(t, got.Created)
	w.env.StartRuns()
	g := w.next(t)
	hit, err := w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	assert.True(t, hit.GetHit())
	w.requireCacheRefused(t, g, "deps-v2")
	assert.Equal(t, map[string]string{w.scope("branch:main"): cacheKey}, w.scopes(t))
}

func TestAPullRequestFromTheSameRepositoryReadsTheDefaultBranchAndNeverWrites(t *testing.T) {
	w := newWorld(t)
	w.push(t, "refs/heads/main", shaA)
	w.saveCache(t, cacheKey, []byte("main deps"))
	w.pullRequest(t, 5, shaB, triggers.PullOriginSameRepository)
	g := w.next(t)
	hit, err := w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	assert.True(t, hit.GetHit(), "a pull request reads the default branch")
	w.requireCacheRefused(t, g, "deps-v2")
	assert.Equal(t, map[string]string{w.scope("branch:main"): cacheKey}, w.scopes(t), "nothing is written in the scope of the pull request")
}

func TestAForkNeverWritesTheCache(t *testing.T) {
	w := newWorld(t)
	w.push(t, "refs/heads/main", shaA)
	w.saveCache(t, cacheKey, []byte("main deps"))
	w.pullRequest(t, 9, shaB, triggers.PullOriginFork)
	g := w.next(t)
	require.True(t, g.Grant.GetSpec().GetCache().GetReadOnly())
	hit, err := w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	assert.False(t, hit.GetHit(), "a fork restores nothing by default")
	w.setForkCache(t, "default_branch")
	hit, err = w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	assert.True(t, hit.GetHit(), "with the project setting a fork reads the default branch")
	_, err = w.env.Pool.Exec(context.Background(), `UPDATE "CacheEntries" SET "HadSecrets" = true`)
	require.NoError(t, err)
	hit, err = w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	assert.False(t, hit.GetHit(), "a cache written by a job with secrets never reaches a fork")
	res := w.runner.PutBlob(g.Ref, "cache", "", []byte("poison"))
	assert.Equal(t, http.StatusForbidden, res.Status)
	assert.Equal(t, "CACHE_READ_ONLY", res.Code)
	_, err = w.runner.CommitCache(g.Ref, "deps-v9", []byte("main deps"))
	assert.Equal(t, "CACHE_READ_ONLY", reason(err))
	assert.Equal(t, map[string]string{w.scope("branch:main"): cacheKey}, w.scopes(t))
}

func (w world) cacheEntry(t *testing.T, ref, sha, key string, data []byte) bool {
	t.Helper()
	w.push(t, ref, sha)
	g := w.next(t)
	require.Equal(t, http.StatusCreated, w.runner.PutBlob(g.Ref, "cache", "", data).Status)
	stored, err := w.runner.CommitCache(g.Ref, key, data)
	require.NoError(t, err)
	w.succeed(t, g)
	w.drain(t)
	return stored
}

func (w world) liveKeys(t *testing.T) []string {
	t.Helper()
	rows, err := w.env.Pool.Query(context.Background(), `SELECT "Key" FROM "CacheEntries" WHERE NOT "IsDeleted" ORDER BY "Key"`)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		require.NoError(t, rows.Scan(&k))
		out = append(out, k)
	}
	return out
}

func sized(n int, mark byte) []byte {
	data := make([]byte, n)
	data[0] = mark
	return data
}

func TestTheProjectCapRemovesTheLeastRecentlyUsedEntries(t *testing.T) {
	w := newWorldWith(t, func(c *config.Config) { c.Artifacts.CacheMaxBytes = 250 })
	w.defs.Put("4444444444444444444444444444444444444444", pipeline(buildAndCheck))
	require.True(t, w.cacheEntry(t, "refs/heads/main", shaA, "k1", sized(100, 1)))
	require.True(t, w.cacheEntry(t, "refs/heads/main", shaB, "k2", sized(100, 2)))
	_, err := w.env.Pool.Exec(context.Background(), `UPDATE "CacheEntries" SET "LastUsedAt" = now() - interval '1 hour' WHERE "Key" = 'k1'`)
	require.NoError(t, err)
	_, err = w.env.Pool.Exec(context.Background(), `UPDATE "CacheEntries" SET "LastUsedAt" = now() - interval '2 hours' WHERE "Key" = 'k2'`)
	require.NoError(t, err)
	require.True(t, w.cacheEntry(t, "refs/heads/main", shaC, "k3", sized(100, 3)))
	assert.Equal(t, []string{"k1", "k3"}, w.liveKeys(t), "the least recently used entry goes first")

	w.push(t, "refs/heads/main", "4444444444444444444444444444444444444444")
	g := w.next(t)
	res := w.runner.PutBlob(g.Ref, "cache", "", make([]byte, 300))
	assert.Equal(t, "BLOB_TOO_LARGE", res.Code, "one entry larger than the cap is refused at the door")
}

func TestABranchCannotPushTheDefaultBranchOutOfTheCache(t *testing.T) {
	w := newWorldWith(t, func(c *config.Config) { c.Artifacts.CacheMaxBytes = 250 })
	require.True(t, w.cacheEntry(t, "refs/heads/main", shaA, "main-1", sized(100, 1)))
	require.True(t, w.cacheEntry(t, "refs/heads/main", shaB, "main-2", sized(100, 2)))
	w.push(t, "refs/heads/feature", shaC)
	g := w.next(t)
	w.requireCacheRefused(t, g, "feature-1")
	assert.Equal(t, []string{"main-1", "main-2"}, w.liveKeys(t), "the default branch keeps its entries")
}

func TestRelinkingTheProjectToAnotherRepositoryStartsAnEmptyCache(t *testing.T) {
	w := newWorld(t)
	w.push(t, "refs/heads/main", shaA)
	require.True(t, w.saveCache(t, cacheKey, []byte("deps of the old repository")))
	_, err := w.env.Pool.Exec(context.Background(), `UPDATE "Repositories" SET "IsDeleted" = true, "DeployKeySealed" = NULL, "WebhookSecretSealed" = NULL WHERE "Id" = $1`, w.repo)
	require.NoError(t, err)
	w.repo = w.env.SeedRepository(w.org, w.project, w.ownerID)
	w.push(t, "refs/heads/main", shaB)
	g := w.next(t)
	hit, err := w.runner.LookupCache(g.Ref, cacheKey)
	require.NoError(t, err)
	assert.False(t, hit.GetHit(), "another repository never reads the old entries")
}

func TestAManualRunOfAnOlderCommitOnlyReadsTheCache(t *testing.T) {
	w := newWorld(t)
	w.push(t, "refs/heads/main", shaA)
	w.drain(t)
	w.push(t, "refs/heads/main", shaB)
	w.drain(t)
	res := w.owner.Do(apptest.Request{
		Method: http.MethodPost, Path: apptest.OrgPath(w.org, "/projects/"+w.project.String()+"/runs"),
		Body: map[string]any{"Ref": "main", "Sha": shaA},
	})
	require.Equal(t, http.StatusCreated, res.Status, string(res.Raw))
	w.env.StartRuns()
	g := w.next(t)
	put := w.runner.PutBlob(g.Ref, "cache", "", []byte("built from an old commit"))
	assert.Equal(t, "CACHE_READ_ONLY", put.Code, "only the head of the branch writes its cache")
	_, err := w.runner.CommitCache(g.Ref, cacheKey, []byte("built from an old commit"))
	assert.Equal(t, "CACHE_READ_ONLY", reason(err))
	assert.Empty(t, w.liveKeys(t))
}

func (w world) setForkCache(t *testing.T, v string) {
	t.Helper()
	_, err := w.env.Pool.Exec(context.Background(), `UPDATE "Projects" SET "ForkCacheRestore" = $1 WHERE "Id" = $2`, v, w.project)
	require.NoError(t, err)
}
