package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	auditanchor "github.com/Khaymah/dhow/apps/server/internal/Core/AuditAnchor"
	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Audit/Models"
)

const (
	walkBatch   = 500
	viaKey      = "Via"
	viaIDKey    = "ViaId"
	viaAPIToken = "api_token"
)

var ErrEventNotFound = errors.New("audit event not found")

type DB interface {
	sqlc.DBTX
	dbtx.Beginner
}

type Service struct {
	db      DB
	log     *slog.Logger
	now     func() time.Time
	anchors auditanchor.Keys
}

func (s *Service) WithAnchorKeys(k auditanchor.Keys) *Service {
	s.anchors = k
	return s
}

func NewService(db DB, log *slog.Logger, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, log: log, now: now}
}

func (s *Service) Handle(ctx context.Context, ev eventbus.Event) error {
	ctx = context.WithoutCancel(ctx)
	a, ok := ev.Payload.(eventbus.Audited)
	if !ok {
		return fmt.Errorf("audit event %s carries an unexpected payload", ev.Name)
	}
	chains := make([]*uuid.UUID, 0, max(len(a.OrganizationIDs), 1))
	ids := append([]uuid.UUID(nil), a.OrganizationIDs...)
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	for i := range ids {
		chains = append(chains, &ids[i])
	}
	if len(chains) == 0 {
		chains = append(chains, nil)
	}
	for _, org := range chains {
		if err := s.append(ctx, org, ev.Name, a); err != nil {
			return fmt.Errorf("record audit event %s: %w", ev.Name, err)
		}
	}
	return nil
}

func withCredential(ctx context.Context, data map[string]string) map[string]string {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok || !p.ViaToken() {
		return data
	}
	data[viaKey], data[viaIDKey] = viaAPIToken, p.TokenID.String()
	return data
}

func chainKey(org *uuid.UUID) string {
	if org == nil {
		return config.AuditChainInstance
	}
	return config.AuditChainOrgPrefix + org.String()
}

func (s *Service) append(ctx context.Context, org *uuid.UUID, action string, a eventbus.Audited) error {
	if a.Tx != nil {
		return s.appendIn(ctx, a.Tx, org, action, a)
	}
	return dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		return s.appendIn(ctx, q, org, action, a)
	})
}

func (s *Service) appendIn(ctx context.Context, q *sqlc.Queries, org *uuid.UUID, action string, a eventbus.Audited) error {
	if err := q.LockAuditChain(ctx, chainKey(org)); err != nil {
		return err
	}
	prev, err := q.GetLastAuditHash(ctx, org)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if prev, err = s.chainStart(ctx, q, org); err != nil {
			return err
		}
	case err != nil:
		return err
	}
	id, err := q.NextAuditId(ctx)
	if err != nil {
		return err
	}
	ev := models.Event{
		ID:             id,
		CreatedAt:      s.now().UTC().Truncate(time.Microsecond),
		OrganizationID: org,
		ActorUserID:    a.ActorUserID,
		Action:         action,
		TargetType:     a.TargetType,
		TargetID:       a.TargetID,
		IP:             a.IP,
		Data:           withCredential(ctx, s.sanitizeData(ctx, action, a.Data)),
		PrevHash:       prev,
	}
	if ev.Hash, err = models.ComputeHash(prev, ev); err != nil {
		return err
	}
	data, err := json.Marshal(ev.Data)
	if err != nil {
		return fmt.Errorf("encode audit data: %w", err)
	}
	return q.InsertAuditEvent(ctx, sqlc.InsertAuditEventParams{
		ID: ev.ID, CreatedAt: ev.CreatedAt, OrganizationID: org, ActorUserID: ev.ActorUserID, Action: ev.Action,
		TargetType: ev.TargetType, TargetID: ev.TargetID, Ip: ev.IP, Data: data, PrevHash: prev, Hash: ev.Hash,
	})
}

func (s *Service) chainStart(ctx context.Context, q *sqlc.Queries, org *uuid.UUID) ([]byte, error) {
	anchor, err := q.GetAuditAnchor(ctx, chainKey(org))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return models.GenesisHash(), nil
	case err != nil:
		return nil, err
	}
	return anchor.LastHash, nil
}

func text(v string) pgtype.Text { return pgtype.Text{String: v, Valid: v != ""} }

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

func (s *Service) List(ctx context.Context, org uuid.UUID, f models.Filter, page, limit int) ([]models.Event, int64, error) {
	q := sqlc.New(s.db)
	category, action, from, to := text(f.Category), text(f.Action), utc(f.From), utc(f.To)
	total, err := q.CountAuditEvents(ctx, sqlc.CountAuditEventsParams{
		OrganizationID: &org, Category: category, Action: action, ActorUserID: f.ActorUserID, FromTime: from, ToTime: to,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.ListAuditEvents(ctx, sqlc.ListAuditEventsParams{
		OrganizationID: &org, Category: category, Action: action, ActorUserID: f.ActorUserID, FromTime: from, ToTime: to,
		PageLimit: int32(limit), PageOffset: int32((page - 1) * limit), //nolint:gosec // limit and page are bounded by response.PageParams.
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]models.Event, 0, len(rows))
	for _, r := range rows {
		ev, err := decodeEvent(sqlc.GetAuditEventRow(r))
		if err != nil {
			return nil, 0, err
		}
		out = append(out, ev)
	}
	return out, total, nil
}

func (s *Service) Get(ctx context.Context, org, id uuid.UUID) (models.Event, error) {
	row, err := sqlc.New(s.db).GetAuditEvent(ctx, sqlc.GetAuditEventParams{OrganizationID: &org, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Event{}, ErrEventNotFound
	}
	if err != nil {
		return models.Event{}, err
	}
	return decodeEvent(row)
}

func decodeEvent(r sqlc.GetAuditEventRow) (models.Event, error) {
	data := map[string]string{}
	if err := json.Unmarshal(r.Data, &data); err != nil {
		return models.Event{}, fmt.Errorf("decode audit data: %w", err)
	}
	return models.Event{
		ID: r.Id, CreatedAt: r.CreatedAt, OrganizationID: r.OrganizationId, ActorUserID: r.ActorUserId, Action: r.Action,
		TargetType: r.TargetType, TargetID: r.TargetId, IP: r.Ip, Data: data,
	}, nil
}

func (s *Service) checkAnchor(ctx context.Context, row sqlc.GetAuditAnchorRow) error {
	return auditanchor.Check(ctx, s.anchors, auditanchor.Anchor{
		ChainKey: row.ChainKey, LastSeq: row.LastSeq, LastHash: row.LastHash, PrunedCount: row.PrunedCount, PrunedThrough: row.PrunedThrough,
	}, auditanchor.Seal{KeyVersion: row.MacKeyVersion, Mac: row.Mac})
}

func (s *Service) Verify(ctx context.Context, org uuid.UUID) (models.VerifyResult, error) {
	q := sqlc.New(s.db)
	result := models.VerifyResult{Valid: true}
	var after int64
	prev := models.GenesisHash()
	anchor, err := q.GetAuditAnchor(ctx, chainKey(&org))
	switch {
	case err == nil:
		if err := s.checkAnchor(ctx, anchor); err != nil {
			s.log.WarnContext(ctx, "the audit anchor failed its check", "chain", anchor.ChainKey, "error", err)
			return models.VerifyResult{Valid: false}, nil
		}
		prev, after = anchor.LastHash, anchor.LastSeq
	case !errors.Is(err, pgx.ErrNoRows):
		return models.VerifyResult{}, err
	}
	for {
		rows, err := q.WalkAuditChain(ctx, sqlc.WalkAuditChainParams{OrganizationID: &org, AfterSeq: after, PageLimit: walkBatch})
		if err != nil {
			return models.VerifyResult{}, err
		}
		for _, r := range rows {
			data := map[string]string{}
			if err := json.Unmarshal(r.Data, &data); err != nil {
				return models.VerifyResult{}, fmt.Errorf("decode audit data: %w", err)
			}
			ev := models.Event{
				ID: r.Id, CreatedAt: r.CreatedAt, OrganizationID: r.OrganizationId, ActorUserID: r.ActorUserId, Action: r.Action,
				TargetType: r.TargetType, TargetID: r.TargetId, IP: r.Ip, Data: data, PrevHash: r.PrevHash, Hash: r.Hash,
			}
			want, err := models.ComputeHash(r.PrevHash, ev)
			if err != nil {
				return models.VerifyResult{}, err
			}
			linked := bytes.Equal(prev, r.PrevHash)
			if !linked || !bytes.Equal(want, r.Hash) {
				id := r.Id
				return models.VerifyResult{Valid: false, Checked: result.Checked + 1, FirstBrokenID: &id}, nil
			}
			result.Checked++
			prev, after = r.Hash, r.Seq
		}
		if len(rows) < walkBatch {
			return result, nil
		}
	}
}
