package e2e_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

const (
	exportTotalCap   = 100 << 10
	exportFreeMargin = 1 << 10
)

func (w world) countExports(t *testing.T) int {
	t.Helper()
	return w.env.CountRows(`SELECT count(*) FROM "JobLogExports" WHERE NOT "IsDeleted"`)
}

func (w world) postExport(c *apptest.Client, job uuid.UUID, lang string) apptest.Response {
	return c.Do(apptest.Request{Method: http.MethodPost, Path: w.exportsPath(job, ""), Headers: map[string]string{"Accept-Language": lang}})
}

func (w world) seedReadyExports(t *testing.T, job, user uuid.UUID, count int, bytes int64) {
	t.Helper()
	var attempt uuid.UUID
	require.NoError(t, w.env.Pool.QueryRow(context.Background(), `SELECT "Id" FROM "JobAttempts" WHERE "JobId" = $1`, job).Scan(&attempt))
	for i := range count {
		_, err := w.env.Pool.Exec(context.Background(), `
			INSERT INTO "JobLogExports" ("OrganizationId", "JobId", "AttemptId", "UserId", "State", "LastSeq", "Bytes", "ExpiresAt")
			VALUES ($1, $2, $3, $4, 'ready', $5 + 1000, $6, now() + interval '5 minutes')`, w.org, job, attempt, user, i, bytes)
		require.NoError(t, err)
	}
}

func TestAReadyExportOfTheSameLogEndIsReusedInsteadOfWritingAnotherFile(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	appendLarge(t, r, g, 4)
	first := w.startExport(t, w.owner, id)
	w.readyExport(t, w.owner, id, uuid.MustParse(first.Id))

	again := w.startExport(t, w.owner, id)
	assert.Equal(t, first.Id, again.Id)
	assert.Equal(t, "ready", again.State)
	assert.Equal(t, 1, w.countExports(t))
	entries, err := os.ReadDir(w.exportDir())
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	r.MustAppend(g.Ref, apptest.Chunk(5, "a new line\n"))
	next := w.startExport(t, w.owner, id)
	assert.NotEqual(t, first.Id, next.Id, "a longer log is a new export")
}

func TestAUserAtTheExportCapIsRefusedWithATranslatedMessageAndOthersAreNot(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	appendLarge(t, r, g, 2)
	w.seedReadyExports(t, id, w.ownerID, config.LogExportsPerUser, 1)
	require.NoError(t, w.env.Wired.Jobs.PrepareExports())

	en := w.postExport(w.owner, id, "en")
	require.Equal(t, http.StatusTooManyRequests, en.Status, string(en.Raw))
	require.NotNil(t, en.Error)
	assert.Equal(t, "LOG_EXPORT_LIMIT", en.Error.Code)
	assert.NotEmpty(t, en.Header.Get("Retry-After"))
	ar := w.postExport(w.owner, id, "ar")
	require.NotNil(t, ar.Error)
	assert.NotEqual(t, en.Error.Message, ar.Error.Message)
	assert.Equal(t, config.LogExportsPerUser, w.countExports(t), "nothing new was written")

	dev, _ := w.env.SignedIn(w.org, "dev-export-cap@example.com", "developer")
	assert.Equal(t, http.StatusAccepted, w.postExport(dev, id, "en").Status)
}

func TestTheExportsOfTheWholeInstanceCannotPassTheTotalBytesCap(t *testing.T) {
	w := setup(t, apptest.NewWithOptions(t, apptest.Options{Export: app.ExportSettings{TotalMax: exportTotalCap}}))
	id, r, g := w.running(t)
	appendLarge(t, r, g, 2)
	first := w.startExport(t, w.owner, id)
	w.readyExport(t, w.owner, id, uuid.MustParse(first.Id))

	dev, _ := w.env.SignedIn(w.org, "dev-export-total@example.com", "developer")
	res := w.postExport(dev, id, "en")
	require.Equal(t, http.StatusTooManyRequests, res.Status, string(res.Raw))
	require.NotNil(t, res.Error)
	assert.Equal(t, "LOG_EXPORT_LIMIT", res.Error.Code)
	assert.Equal(t, 1, w.countExports(t))

	_, err := w.env.Pool.Exec(context.Background(), `UPDATE "JobLogExports" SET "ExpiresAt" = now() - interval '1 second'`)
	require.NoError(t, err)
	assert.Equal(t, http.StatusAccepted, w.postExport(dev, id, "en").Status, "room returns when the old export expires")
}

func TestAnExportIsRefusedWhenItWouldEatTheFreeSpaceReserveAndFailsClosedWhenSpaceIsUnknown(t *testing.T) {
	var free atomic.Int64
	var failing atomic.Bool
	free.Store(config.BlobFreeSpaceReserve + exportFreeMargin)
	w := setup(t, apptest.NewWithOptions(t, apptest.Options{Export: app.ExportSettings{FreeSpace: func(string) (int64, error) {
		if failing.Load() {
			return 0, errors.New("statfs failed")
		}
		return free.Load(), nil
	}}}))
	id, r, g := w.running(t)
	appendLarge(t, r, g, 2)
	require.NoError(t, w.env.Wired.Jobs.PrepareExports())

	res := w.postExport(w.owner, id, "en")
	require.Equal(t, http.StatusInsufficientStorage, res.Status, string(res.Raw))
	require.NotNil(t, res.Error)
	assert.Equal(t, "STORAGE_FULL", res.Error.Code)
	assert.Zero(t, w.countExports(t))

	failing.Store(true)
	assert.Equal(t, http.StatusInternalServerError, w.postExport(w.owner, id, "en").Status)
	assert.Zero(t, w.countExports(t))
	assert.Zero(t, w.env.Wired.Jobs.OpenLogStreams(), "a refused export frees its budget slot")

	failing.Store(false)
	free.Store(config.BlobFreeSpaceReserve + 1<<30)
	assert.Equal(t, http.StatusAccepted, w.postExport(w.owner, id, "en").Status)
}

func TestNewExportsFromOneUserAreRateLimitedOnTheirOwn(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	require.NoError(t, w.env.Wired.Jobs.PrepareExports())
	var limited bool
	for i := 1; i <= config.LogExportBurst+2 && !limited; i++ {
		r.MustAppend(g.Ref, apptest.Chunk(int64(i), "line\n"))
		res := w.postExport(w.owner, id, "en")
		if res.Status == http.StatusTooManyRequests {
			require.NotNil(t, res.Error)
			assert.Equal(t, "RATE_LIMITED", res.Error.Code)
			assert.Equal(t, config.LogExportBurst+1, i)
			limited = true
			continue
		}
		require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
		w.readyExport(t, w.owner, id, uuid.MustParse(decodeExport(t, res).Id))
	}
	assert.True(t, limited)
}
