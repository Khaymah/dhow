package jobs

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Jobs/Models"
)

const (
	exportDirMode  = 0o700
	exportFileMode = 0o600
	exportSuffix   = ".log"
	exportPart     = ".part"
	utf8Replace    = 3
)

var (
	errExportTooLarge = errors.New("the log is larger than an export may be")
	errExportStopped  = errors.New("the server is stopping")
)

func (s *Service) PrepareExports() error {
	if s.exportDir == "" {
		return nil
	}
	if err := os.MkdirAll(s.exportDir, exportDirMode); err != nil {
		return fmt.Errorf("create the log export directory: %w", err)
	}
	info, err := os.Lstat(s.exportDir)
	switch {
	case err != nil:
		return fmt.Errorf("check the log export directory: %w", err)
	case !info.IsDir():
		return fmt.Errorf("the log export path %s is not a directory", s.exportDir)
	case info.Mode().Perm()&0o077 != 0:
		return fmt.Errorf("the log export directory %s is open to group or others (%04o)", s.exportDir, info.Mode().Perm())
	}
	return nil
}

func (s *Service) exportPath(id uuid.UUID, suffix string) string {
	return filepath.Join(s.exportDir, id.String()+suffix)
}

func exportOf(id uuid.UUID, attempt int, state string, bytes pgtype.Int8, expires *time.Time) models.LogExport {
	out := models.LogExport{ID: id, Attempt: attempt, State: state, ExpiresAt: expires}
	if bytes.Valid {
		out.Bytes = &bytes.Int64
	}
	return out
}

func (s *Service) takeExportSlot() (func(), error) {
	select {
	case s.exportSlots <- struct{}{}:
		return func() { <-s.exportSlots }, nil
	default:
		return nil, apperrors.TooManyStreams(config.LogStreamRetryAfter)
	}
}

func (s *Service) StartExport(ctx context.Context, user, org, job uuid.UUID, attempt *int) (models.LogExport, error) {
	if s.exportDir == "" {
		return models.LogExport{}, apperrors.ServiceUnavailable()
	}
	if err := s.exportRate.allow(user, time.Now()); err != nil {
		return models.LogExport{}, err
	}
	a, err := s.logAttempt(ctx, org, job, attempt)
	if err != nil {
		return models.LogExport{}, err
	}
	existing, err := s.reusableExport(ctx, user, org, a)
	if err != nil {
		return models.LogExport{}, err
	}
	if existing != nil {
		return *existing, nil
	}
	release, err := s.streams.acquire(user, org)
	if err != nil {
		return models.LogExport{}, err
	}
	slot, err := s.takeExportSlot()
	if err != nil {
		release()
		return models.LogExport{}, err
	}
	s.exportMu.Lock()
	defer s.exportMu.Unlock()
	unclaim, err := s.admitExport(ctx, user, org, a.LogBytes)
	if err != nil {
		slot()
		release()
		return models.LogExport{}, err
	}
	row, err := s.queries().CreateLogExport(ctx, sqlc.CreateLogExportParams{
		OrganizationID: org, JobID: job, AttemptID: a.Id, UserID: user, LastSeq: a.LastSeq,
	})
	if err != nil {
		unclaim()
		slot()
		release()
		if errors.Is(err, pgx.ErrNoRows) {
			return s.preparingExport(ctx, user, org, a)
		}
		return models.LogExport{}, apperrors.Internal(err)
	}
	s.background.Add(1)
	go s.prepareExport(context.WithoutCancel(ctx), row.Id, org, a, row.LastSeq, func() {
		unclaim()
		slot()
		release()
	})
	return exportOf(row.Id, int(a.Number), row.State, row.Bytes, row.ExpiresAt), nil
}

func (s *Service) preparingExport(ctx context.Context, user, org uuid.UUID, a sqlc.GetLogAttemptRow) (models.LogExport, error) {
	row, err := s.queries().FindPreparingLogExport(ctx, sqlc.FindPreparingLogExportParams{OrganizationID: org, UserID: user, AttemptID: a.Id})
	if errors.Is(err, pgx.ErrNoRows) {
		return models.LogExport{}, apperrors.Conflict()
	}
	if err != nil {
		return models.LogExport{}, apperrors.Internal(err)
	}
	return exportOf(row.Id, int(a.Number), row.State, row.Bytes, row.ExpiresAt), nil
}

func (s *Service) GetExport(ctx context.Context, user, org, job, id uuid.UUID) (models.LogExport, error) {
	row, err := s.queries().GetLogExport(ctx, sqlc.GetLogExportParams{ID: id, OrganizationID: org, JobID: job, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return models.LogExport{}, apperrors.NotFound()
	}
	if err != nil {
		return models.LogExport{}, apperrors.Internal(err)
	}
	if row.State == models.ExportReady && row.ExpiresAt != nil && !row.ExpiresAt.After(time.Now()) {
		return models.LogExport{}, apperrors.NotFound()
	}
	return exportOf(row.Id, int(row.Attempt), row.State, row.Bytes, row.ExpiresAt), nil
}

func (s *Service) prepareExport(ctx context.Context, id, org uuid.UUID, a sqlc.GetLogAttemptRow, last int64, done func()) {
	defer s.background.Done()
	defer done()
	ctx, cancel := context.WithTimeout(ctx, config.LogExportPrepareMax)
	defer cancel()
	size, err := s.writeExport(ctx, id, org, a, last)
	q := s.queries()
	if err != nil {
		s.log.WarnContext(ctx, "a job log export failed", slog.String("Export", id.String()), slog.String("Error", err.Error()))
		s.removeExport(id)
		if ferr := q.MarkLogExportFailed(context.WithoutCancel(ctx), sqlc.MarkLogExportFailedParams{OrganizationID: org, ID: id}); ferr != nil {
			s.log.ErrorContext(ctx, "a failed job log export was not recorded", slog.String("Export", id.String()), slog.String("Error", ferr.Error()))
		}
		return
	}
	expires := time.Now().Add(config.LogExportTTL)
	n, err := q.MarkLogExportReady(context.WithoutCancel(ctx), sqlc.MarkLogExportReadyParams{OrganizationID: org, ID: id, Bytes: pgtype.Int8{Int64: size, Valid: true}, ExpiresAt: &expires})
	if err != nil || n == 0 {
		s.removeExport(id)
		s.log.ErrorContext(ctx, "a prepared job log export was not recorded", slog.String("Export", id.String()), slog.Any("Error", err))
	}
}

func (s *Service) removeExport(id uuid.UUID) {
	for _, suffix := range []string{exportPart, exportSuffix} {
		if err := os.Remove(s.exportPath(id, suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("a job log export file was not removed", slog.String("Export", id.String()), slog.String("Error", err.Error()))
		}
	}
}

func (s *Service) writeExport(ctx context.Context, id, org uuid.UUID, a sqlc.GetLogAttemptRow, last int64) (int64, error) {
	part := s.exportPath(id, exportPart)
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, exportFileMode) //nolint:gosec // The directory is private and the name is a generated id.
	if err != nil {
		return 0, fmt.Errorf("create the export file: %w", err)
	}
	size, werr := s.fill(ctx, bufio.NewWriterSize(f, config.LogDownloadChunkBytes), org, a, last)
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return 0, werr
	}
	if err := os.Rename(part, s.exportPath(id, exportSuffix)); err != nil {
		return 0, fmt.Errorf("move the export into place: %w", err)
	}
	return size, nil
}

func (s *Service) fill(ctx context.Context, w *bufio.Writer, org uuid.UUID, a sqlc.GetLogAttemptRow, last int64) (int64, error) {
	limit := utf8Replace * max(s.limits().JobLogMaxBytes, a.LogBytes)
	var written int64
	for from := int64(1); from <= last; {
		select {
		case <-s.stop:
			return 0, errExportStopped
		default:
		}
		chunks, err := s.readChunks(ctx, org, a, from, config.LogStreamBatchRows, config.LogStreamBatchBytes)
		if err != nil {
			return 0, err
		}
		if len(chunks) == 0 {
			break
		}
		for _, c := range chunks {
			if c.Seq > last {
				from = last + 1
				break
			}
			n, err := w.WriteString(c.Text)
			if err != nil {
				return 0, fmt.Errorf("write the export: %w", err)
			}
			if written += int64(n); written > limit {
				return 0, errExportTooLarge
			}
			from = c.Seq + 1
		}
	}
	return written, w.Flush()
}

func (s *Service) OpenExport(ctx context.Context, user, org, job, id uuid.UUID) (*Download, error) {
	row, err := s.queries().GetLogExport(ctx, sqlc.GetLogExportParams{ID: id, OrganizationID: org, JobID: job, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.NotFound()
	}
	if err != nil {
		return nil, apperrors.Internal(err)
	}
	switch {
	case row.State == models.ExportPreparing:
		return nil, apperrors.Conflict()
	case row.State == models.ExportFailed:
		return nil, apperrors.ServiceUnavailable()
	case row.ExpiresAt == nil || !row.ExpiresAt.After(time.Now()) || !row.Bytes.Valid:
		return nil, apperrors.NotFound()
	}
	release, err := s.streams.acquire(user, org)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(s.exportPath(id, exportSuffix), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		release()
		return nil, s.missingExport(id, err)
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != row.Bytes.Int64 {
		_ = f.Close()
		release()
		return nil, apperrors.NotFound()
	}
	closeFile := func() {
		if err := f.Close(); err != nil {
			s.log.Warn("a job log export file was not closed", slog.String("Export", id.String()), slog.String("Error", err.Error()))
		}
	}
	return s.newDownload(ctx, org, rawFilename(job, int(row.Attempt)), f, info.Size(), closeFile, release), nil
}

func (s *Service) missingExport(id uuid.UUID, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return apperrors.NotFound()
	}
	s.log.Error("a job log export file cannot be opened", slog.String("Export", id.String()), slog.String("Error", err.Error()))
	return apperrors.ServiceUnavailable()
}

func (s *Service) RunExportRetention(ctx context.Context) {
	tick := time.NewTicker(config.LogExportSweepEvery)
	defer tick.Stop()
	for {
		if err := s.SweepExports(ctx); err != nil && ctx.Err() == nil {
			s.log.ErrorContext(ctx, "job log export retention failed", slog.String("Error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) SweepExports(ctx context.Context) error {
	if s.exportDir == "" {
		return nil
	}
	q := s.queries()
	now := time.Now()
	stale, err := q.FailStaleLogExports(ctx, now.Add(-config.LogExportPrepareMax-config.LogStreamWriteWait))
	if err != nil {
		return fmt.Errorf("fail stale job log exports: %w", err)
	}
	for _, id := range stale {
		s.removeExport(id)
	}
	gone, err := q.ExpireLogExports(ctx, sqlc.ExpireLogExportsParams{Now: &now, FailedBefore: now.Add(-config.LogExportFailedKeep)})
	if err != nil {
		return fmt.Errorf("expire job log exports: %w", err)
	}
	for _, id := range gone {
		s.removeExport(id)
	}
	return s.sweepOrphanExports(now.Add(-config.LogExportTTL - config.LogExportPrepareMax - config.LogExportFailedKeep))
}

func (s *Service) sweepOrphanExports(before time.Time) error {
	entries, err := os.ReadDir(s.exportDir)
	if err != nil {
		return fmt.Errorf("list the log export directory: %w", err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.ModTime().After(before) {
			continue
		}
		if err := os.Remove(filepath.Join(s.exportDir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("an orphan job log export file was not removed", slog.String("File", e.Name()), slog.String("Error", err.Error()))
		}
	}
	return nil
}
