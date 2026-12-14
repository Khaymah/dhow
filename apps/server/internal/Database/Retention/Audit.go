package retention

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	auditanchor "github.com/Khaymah/dhow/apps/server/internal/Core/AuditAnchor"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
)

const (
	auditTable = "AuditEvents"
	hoursInDay = 24
)

var (
	ErrAuditPurgeMismatch   = errors.New("the audit purge deleted a different number of events than it anchored")
	ErrAuditAnchorUntrusted = errors.New("the stored audit anchor failed its check, so the purge refuses to extend it")
)

func anchorOf(row sqlc.GetAuditAnchorRow) (auditanchor.Anchor, auditanchor.Seal) {
	return auditanchor.Anchor{
		ChainKey: row.ChainKey, LastSeq: row.LastSeq, LastHash: row.LastHash, PrunedCount: row.PrunedCount, PrunedThrough: row.PrunedThrough,
	}, auditanchor.Seal{KeyVersion: row.MacKeyVersion, Mac: row.Mac}
}

func (r *Runner) anchor(ctx context.Context, q *sqlc.Queries, key string, org *uuid.UUID, last sqlc.NextAuditPurgeBatchRow) error {
	total := last.Pruned
	existing, err := q.GetAuditAnchor(ctx, key)
	switch {
	case err == nil:
		anchor, seal := anchorOf(existing)
		if err := auditanchor.Check(ctx, r.anchors, anchor, seal); err != nil {
			return fmt.Errorf("%w: %w", ErrAuditAnchorUntrusted, err)
		}
		total += existing.PrunedCount
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	next := auditanchor.Anchor{ChainKey: key, LastSeq: last.LastSeq, LastHash: last.LastHash, PrunedCount: total, PrunedThrough: last.LastCreatedAt}
	seal, err := auditanchor.Sign(ctx, r.anchors, next)
	if err != nil {
		return err
	}
	return q.UpsertAuditAnchor(ctx, sqlc.UpsertAuditAnchorParams{
		ChainKey: key, OrganizationID: org, LastSeq: next.LastSeq, LastHash: next.LastHash, PrunedTotal: total,
		PrunedThrough: next.PrunedThrough, MacKeyVersion: seal.KeyVersion, Mac: seal.Mac,
	})
}

func auditChainKey(org *uuid.UUID) string {
	if org == nil {
		return config.AuditChainInstance
	}
	return config.AuditChainOrgPrefix + org.String()
}

func (r *Runner) auditPeriod() time.Duration {
	days := max(r.auditDays, config.AuditRetentionMin)
	return time.Duration(days) * hoursInDay * time.Hour
}

func (r *Runner) purgeAudit(ctx context.Context, conn *pgxpool.Conn, now time.Time, report *Report) error {
	before := now.Add(-r.auditPeriod())
	chains, err := sqlc.New(conn).ListAuditChainsDue(ctx, before)
	if err != nil {
		return fmt.Errorf("retention: list the audit chains: %w", err)
	}
	for _, org := range chains {
		for range r.maxBatches {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := r.purgeAuditBatch(ctx, conn, org, before)
			if err != nil {
				return fmt.Errorf("retention: purge %s: %w", auditTable, err)
			}
			report.Batches[auditTable]++
			report.Deleted[auditTable] += n
			if n < int64(r.batch) {
				break
			}
		}
	}
	return nil
}

func (r *Runner) purgeAuditBatch(ctx context.Context, conn *pgxpool.Conn, org *uuid.UUID, before time.Time) (int64, error) {
	var deleted int64
	err := dbtx.Run(ctx, conn, func(q *sqlc.Queries) error {
		key := auditChainKey(org)
		if err := q.LockAuditChain(ctx, key); err != nil {
			return err
		}
		if err := q.EnableAuditPurge(ctx); err != nil {
			return err
		}
		last, err := q.NextAuditPurgeBatch(ctx, sqlc.NextAuditPurgeBatchParams{OrganizationID: org, Batch: r.batch, Before: before})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := r.anchor(ctx, q, key, org, last); err != nil {
			return err
		}
		n, err := q.PurgeAuditEvents(ctx, sqlc.PurgeAuditEventsParams{OrganizationID: org, LastSeq: last.LastSeq})
		if err != nil {
			return err
		}
		if n != last.Pruned {
			return fmt.Errorf("%w: anchored %d, deleted %d", ErrAuditPurgeMismatch, last.Pruned, n)
		}
		deleted = n
		return nil
	})
	return deleted, err
}
