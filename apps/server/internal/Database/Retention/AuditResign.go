package retention

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	auditanchor "github.com/Khaymah/dhow/apps/server/internal/Core/AuditAnchor"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
)

type ResignReport struct {
	Signed  int
	Skipped int
}

func (r *Runner) ResignAuditAnchors(ctx context.Context) (ResignReport, error) {
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return ResignReport{}, fmt.Errorf("retention: acquire a connection: %w", err)
	}
	defer conn.Release()
	return r.resignAudit(ctx, conn)
}

func (r *Runner) resignAudit(ctx context.Context, conn *pgxpool.Conn) (ResignReport, error) {
	var report ResignReport
	if r.anchors == nil {
		return report, nil
	}
	active, err := r.anchors.Active(ctx)
	if err != nil {
		return report, fmt.Errorf("retention: read the active key version: %w", err)
	}
	chains, err := sqlc.New(conn).ListAuditAnchorsOnOtherKeys(ctx, active)
	if err != nil {
		return report, fmt.Errorf("retention: list the audit anchors on older keys: %w", err)
	}
	for _, key := range chains {
		signed, err := r.resignChain(ctx, conn, key)
		if err != nil {
			return report, fmt.Errorf("retention: sign the audit anchor again: %w", err)
		}
		if signed {
			report.Signed++
			continue
		}
		report.Skipped++
	}
	return report, nil
}

func (r *Runner) resignChain(ctx context.Context, conn *pgxpool.Conn, key string) (bool, error) {
	signed := false
	err := dbtx.Run(ctx, conn, func(q *sqlc.Queries) error {
		if err := q.LockAuditChain(ctx, key); err != nil {
			return err
		}
		if err := q.EnableAuditPurge(ctx); err != nil {
			return err
		}
		row, err := q.GetAuditAnchor(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		anchor, seal := anchorOf(row)
		if err := auditanchor.Check(ctx, r.anchors, anchor, seal); err != nil {
			r.log.WarnContext(ctx, "an audit anchor was not signed again because its check failed", "chain", key, "error", err)
			return nil
		}
		fresh, err := auditanchor.Sign(ctx, r.anchors, anchor)
		if err != nil {
			return err
		}
		n, err := q.SignAuditAnchor(ctx, sqlc.SignAuditAnchorParams{
			MacKeyVersion: fresh.KeyVersion, Mac: fresh.Mac, ChainKey: key, LastSeq: anchor.LastSeq, LastHash: anchor.LastHash, PrunedTotal: anchor.PrunedCount,
		})
		signed = n == 1
		return err
	})
	return signed, err
}
