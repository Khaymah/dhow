package jobs

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Jobs/Models"
)

func (s *Service) reusableExport(ctx context.Context, user, org uuid.UUID, a sqlc.GetLogAttemptRow) (*models.LogExport, error) {
	q := s.queries()
	now := time.Now()
	row, err := q.FindReadyLogExport(ctx, sqlc.FindReadyLogExportParams{
		OrganizationID: org, UserID: user, AttemptID: a.Id, LastSeq: a.LastSeq, Now: &now,
	})
	if err == nil {
		out := exportOf(row.Id, int(a.Number), row.State, row.Bytes, row.ExpiresAt)
		return &out, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Internal(err)
	}
	pending, err := q.FindPreparingLogExport(ctx, sqlc.FindPreparingLogExportParams{OrganizationID: org, UserID: user, AttemptID: a.Id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperrors.Internal(err)
	}
	out := exportOf(pending.Id, int(a.Number), pending.State, pending.Bytes, pending.ExpiresAt)
	return &out, nil
}

func (s *Service) admitExport(ctx context.Context, user, org uuid.UUID, need int64) (func(), error) {
	q := s.queries()
	now := time.Now()
	live, err := q.CountLiveLogExports(ctx, sqlc.CountLiveLogExportsParams{OrganizationID: org, UserID: user, Now: &now})
	if err != nil {
		return nil, apperrors.Internal(err)
	}
	if live >= config.LogExportsPerUser {
		return nil, apperrors.LogExportLimit(config.LogExportLimitRetry)
	}
	used, err := q.SumLiveLogExportBytes(ctx, &now)
	if err != nil {
		return nil, apperrors.Internal(err)
	}
	if used+s.exportHeld.Load()+need > s.exportTotal {
		return nil, apperrors.LogExportLimit(config.LogExportLimitRetry)
	}
	free, err := s.exportFree(s.exportDir)
	if err != nil {
		return nil, apperrors.Internal(err)
	}
	if free-s.exportHeld.Load() < need+config.BlobFreeSpaceReserve {
		return nil, apperrors.StorageFull()
	}
	s.exportHeld.Add(need)
	var once sync.Once
	return func() { once.Do(func() { s.exportHeld.Add(-need) }) }, nil
}
