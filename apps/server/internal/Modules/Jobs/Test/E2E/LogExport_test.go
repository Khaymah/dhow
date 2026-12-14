package e2e_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
)

const (
	exportChunkBytes = 32 << 10
	exportBatch      = 16
)

type exportView struct {
	Id        string
	Attempt   int
	State     string
	Bytes     *int64
	ExpiresAt *time.Time
}

func exportLine(seq int) string {
	head := "export line " + strconv.Itoa(seq) + " "
	return head + strings.Repeat("x", exportChunkBytes-len(head)-1) + "\n"
}

func appendLarge(t *testing.T, r *apptest.TestRunner, g *apptest.Grant, chunks int) string {
	t.Helper()
	var want strings.Builder
	for from := 1; from <= chunks; from += exportBatch {
		batch := make([]*runnerv1.LogChunk, 0, exportBatch)
		for seq := from; seq < from+exportBatch && seq <= chunks; seq++ {
			text := exportLine(seq)
			want.WriteString(text)
			batch = append(batch, apptest.Chunk(int64(seq), text))
		}
		r.MustAppend(g.Ref, batch...)
	}
	return want.String()
}

func (w world) exportsPath(job uuid.UUID, rest string) string {
	return w.path("/jobs/" + job.String() + "/logs/exports" + rest)
}

func decodeExport(t *testing.T, res apptest.Response) exportView {
	t.Helper()
	var v exportView
	require.NoError(t, json.Unmarshal(res.Data, &v), string(res.Raw))
	return v
}

func (w world) startExport(t *testing.T, c *apptest.Client, job uuid.UUID) exportView {
	t.Helper()
	require.NoError(t, w.env.Wired.Jobs.PrepareExports())
	res := c.Do(apptest.Request{Method: http.MethodPost, Path: w.exportsPath(job, "")})
	require.Equal(t, http.StatusAccepted, res.Status, string(res.Raw))
	return decodeExport(t, res)
}

func (w world) readyExport(t *testing.T, c *apptest.Client, job, id uuid.UUID) exportView {
	t.Helper()
	var v exportView
	require.Eventually(t, func() bool {
		res := c.Get(w.exportsPath(job, "/"+id.String()))
		if res.Status != http.StatusOK {
			return false
		}
		v = decodeExport(t, res)
		return v.State == "ready"
	}, 20*time.Second, 50*time.Millisecond)
	return v
}

func (w world) exportDir() string {
	return filepath.Join(w.env.Config.Artifacts.BlobDir, config.LogExportDirName)
}

func TestALargeLogIsPreparedInTheBackgroundAndDownloadedFromAFileWithItsLength(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	chunks := config.LogDirectMaxBytes/exportChunkBytes + 8
	want := appendLarge(t, r, g, chunks)

	direct := w.owner.Get(w.path("/jobs/" + id.String() + "/logs/raw"))
	assert.Equal(t, http.StatusRequestEntityTooLarge, direct.Status, "a log past the direct limit is not streamed from the database")

	started := w.startExport(t, w.owner, id)
	assert.Contains(t, []string{"preparing", "ready"}, started.State)
	exportID := uuid.MustParse(started.Id)
	ready := w.readyExport(t, w.owner, id, exportID)
	require.NotNil(t, ready.Bytes)
	assert.Equal(t, int64(len(want)), *ready.Bytes)
	require.NotNil(t, ready.ExpiresAt)
	assert.WithinDuration(t, time.Now().Add(config.LogExportTTL), *ready.ExpiresAt, time.Minute)

	file := w.owner.Get(w.exportsPath(id, "/"+exportID.String()+"/file"))
	require.Equal(t, http.StatusOK, file.Status, string(file.Raw[:min(len(file.Raw), 200)]))
	assert.Equal(t, want, string(file.Raw))
	assert.Equal(t, strconv.Itoa(len(want)), file.Header.Get("Content-Length"))
	assert.Equal(t, `attachment; filename="job-`+id.String()+`-attempt-1.log"`, file.Header.Get("Content-Disposition"))
	assert.Equal(t, "nosniff", file.Header.Get("X-Content-Type-Options"))
	assert.Equal(t, "text/plain; charset=utf-8", file.Header.Get("Content-Type"))
	assert.Equal(t, "no-store", file.Header.Get("Cache-Control"))
	assert.Zero(t, w.env.Wired.Jobs.OpenLogStreams(), "the budget slot is free once the file is sent")
}

func TestAnExportHasTheLengthOfTheLogAtTheMomentOfTheRequest(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	want := appendLarge(t, r, g, 10)
	started := w.startExport(t, w.owner, id)
	r.MustAppend(g.Ref, apptest.Chunk(11, "written after the request\n"))
	ready := w.readyExport(t, w.owner, id, uuid.MustParse(started.Id))
	file := w.owner.Get(w.exportsPath(id, "/"+started.Id+"/file"))
	require.Equal(t, http.StatusOK, file.Status)
	assert.Equal(t, want, string(file.Raw))
	assert.Equal(t, int64(len(want)), *ready.Bytes)
}

func TestAnExportBelongsToTheUserWhoAskedAndToTheirOrganization(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	appendLarge(t, r, g, 4)
	started := w.startExport(t, w.owner, id)
	exportID := uuid.MustParse(started.Id)
	w.readyExport(t, w.owner, id, exportID)
	status, file := "/"+started.Id, "/"+started.Id+"/file"

	dev, _ := w.env.SignedIn(w.org, "dev-export@example.com", "developer")
	assert.Equal(t, http.StatusNotFound, dev.Get(w.exportsPath(id, status)).Status, "another member of the organization cannot see it")
	assert.Equal(t, http.StatusNotFound, dev.Get(w.exportsPath(id, file)).Status, "nor download it")

	other := w.env.SeedOrganization("Other", "other-export")
	outsider := w.env.SeedSession(w.env.SeedUser(other, "outsider-export@example.com", "a long password for outsider", "owner"))
	foreign := "/organizations/" + other.String() + "/jobs/" + id.String() + "/logs/exports"
	assert.Equal(t, http.StatusNotFound, outsider.Get(foreign+file).Status)
	assert.Equal(t, http.StatusNotFound, outsider.Get(foreign+status).Status)

	viewer := w.env.SeedSession(w.env.SeedUser(w.org, "viewer-export@example.com", "a long password for viewer", "viewer"))
	assert.Equal(t, http.StatusForbidden, viewer.Do(apptest.Request{Method: http.MethodPost, Path: w.exportsPath(id, "")}).Status)
	assert.Equal(t, http.StatusUnauthorized, (&apptest.Client{Env: w.env}).Get(w.exportsPath(id, file)).Status)
}

func TestTheDownloadChecksTheMemberAgainWhenItStarts(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	appendLarge(t, r, g, 4)
	dev, devID := w.env.SignedIn(w.org, "dev-late@example.com", "developer")
	started := w.startExport(t, dev, id)
	w.readyExport(t, dev, id, uuid.MustParse(started.Id))

	_, err := w.env.Pool.Exec(context.Background(), `UPDATE "Memberships" SET "IsDeleted" = true WHERE "UserId" = $1 AND "OrganizationId" = $2`, devID, w.org)
	require.NoError(t, err)

	res := dev.Get(w.exportsPath(id, "/"+started.Id+"/file"))
	assert.NotEqual(t, http.StatusOK, res.Status, "a member removed after the file was ready gets nothing")
	assert.NotContains(t, string(res.Raw), "export line")
}

func TestAnExpiredExportAnswersNotFoundAndTheSweepRemovesItsFileAndRecord(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	appendLarge(t, r, g, 4)
	started := w.startExport(t, w.owner, id)
	w.readyExport(t, w.owner, id, uuid.MustParse(started.Id))
	path := filepath.Join(w.exportDir(), started.Id+".log")
	_, err := os.Stat(path)
	require.NoError(t, err)

	_, err = w.env.Pool.Exec(context.Background(), `UPDATE "JobLogExports" SET "ExpiresAt" = now() - interval '1 second' WHERE "Id" = $1`, started.Id)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, w.owner.Get(w.exportsPath(id, "/"+started.Id)).Status)
	assert.Equal(t, http.StatusNotFound, w.owner.Get(w.exportsPath(id, "/"+started.Id+"/file")).Status)

	require.NoError(t, w.env.Wired.Jobs.SweepExports(context.Background()))
	_, err = os.Stat(path)
	assert.ErrorIs(t, err, os.ErrNotExist, "the prepared file is cleaned by retention")
	var deleted bool
	require.NoError(t, w.env.Pool.QueryRow(context.Background(), `SELECT "IsDeleted" FROM "JobLogExports" WHERE "Id" = $1`, started.Id).Scan(&deleted))
	assert.True(t, deleted, "the record is soft deleted")
}

func TestAnExportThatNeverFinishedIsFailedByTheSweepAndItsPartIsRemoved(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	appendLarge(t, r, g, 2)
	require.NoError(t, w.env.Wired.Jobs.PrepareExports())
	var attempt uuid.UUID
	require.NoError(t, w.env.Pool.QueryRow(context.Background(), `SELECT "Id" FROM "JobAttempts" WHERE "JobId" = $1`, id).Scan(&attempt))
	var exportID uuid.UUID
	require.NoError(t, w.env.Pool.QueryRow(context.Background(), `
		INSERT INTO "JobLogExports" ("OrganizationId", "JobId", "AttemptId", "UserId", "LastSeq", "CreatedAt")
		VALUES ($1, $2, $3, $4, 2, now() - interval '2 hours') RETURNING "Id"`, w.org, id, attempt, w.ownerID).Scan(&exportID))
	part := filepath.Join(w.exportDir(), exportID.String()+".part")
	require.NoError(t, os.WriteFile(part, []byte("half"), 0o600))

	require.NoError(t, w.env.Wired.Jobs.SweepExports(context.Background()))
	res := w.owner.Get(w.exportsPath(id, "/"+exportID.String()))
	require.Equal(t, http.StatusOK, res.Status)
	assert.Equal(t, "failed", decodeExport(t, res).State)
	_, err := os.Stat(part)
	assert.ErrorIs(t, err, os.ErrNotExist)
	assert.Equal(t, http.StatusServiceUnavailable, w.owner.Get(w.exportsPath(id, "/"+exportID.String()+"/file")).Status)
}

func TestARequestForAnAttemptThatIsAlreadyBeingPreparedAnswersTheSameExport(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	appendLarge(t, r, g, 2)
	require.NoError(t, w.env.Wired.Jobs.PrepareExports())
	var attempt uuid.UUID
	require.NoError(t, w.env.Pool.QueryRow(context.Background(), `SELECT "Id" FROM "JobAttempts" WHERE "JobId" = $1`, id).Scan(&attempt))
	var exportID uuid.UUID
	require.NoError(t, w.env.Pool.QueryRow(context.Background(), `
		INSERT INTO "JobLogExports" ("OrganizationId", "JobId", "AttemptId", "UserId", "LastSeq")
		VALUES ($1, $2, $3, $4, 2) RETURNING "Id"`, w.org, id, attempt, w.ownerID).Scan(&exportID))

	started := w.startExport(t, w.owner, id)
	assert.Equal(t, exportID.String(), started.Id)
	assert.Equal(t, "preparing", started.State)
	assert.Equal(t, http.StatusConflict, w.owner.Get(w.exportsPath(id, "/"+started.Id+"/file")).Status, "a file that is not ready is not served")
}

func TestARemovedMemberIsCutMidDownloadAndTheFileEndsShortOfItsLength(t *testing.T) {
	w := newWorld(t)
	id, r, g := w.running(t)
	require.Eventually(t, w.env.Wired.Options.Events.Hub().Healthy, eventWait, 10*time.Millisecond)
	want := appendLarge(t, r, g, 24<<20/exportChunkBytes)
	dev, devID := w.env.SignedIn(w.org, "dev-cut-file@example.com", "developer")
	started := w.startExport(t, dev, id)
	w.readyExport(t, dev, id, uuid.MustParse(started.Id))

	srv := w.env.Serve()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+config.APIPrefix+w.exportsPath(id, "/"+started.Id+"/file"), http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Cookie", config.SessionCookieName+"="+dev.Cookie)
	res, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	assert.Equal(t, strconv.Itoa(len(want)), res.Header.Get("Content-Length"))
	head := make([]byte, exportChunkBytes)
	_, err = io.ReadFull(res.Body, head)
	require.NoError(t, err)

	w.removeMember(t, devID)

	rest, err := io.ReadAll(res.Body)
	require.Error(t, err, "the client must see a failed download, never a file that looks whole")
	assert.Less(t, len(head)+len(rest), len(want))
}
