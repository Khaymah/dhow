package updates

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	mailer "github.com/Khaymah/dhow/apps/server/internal/Core/Mail"
	ratelimit "github.com/Khaymah/dhow/apps/server/internal/Core/RateLimit"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates/Models"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const targetUpdates = "update_feed"

type Publisher interface {
	Publish(ctx context.Context, event eventbus.Event) error
}

type Options struct {
	DB        *pgxpool.Pool
	Feed      *updatefeed.Client
	StateKey  []byte
	Values    *keys.Values
	Settings  func() settingspec.Updates
	Network   config.Updates
	Version   string
	Mailer    mailer.Sender
	Bus       Publisher
	PublicURL string
	Log       *slog.Logger
	Now       func() time.Time
	Jitter    func() time.Duration
	Helper    Helper
	Factors   auth.FactorConfirmer
	Limiter   ratelimit.Limiter
}

type Service struct {
	db        *pgxpool.Pool
	feed      *updatefeed.Client
	stateKey  []byte
	state     *keys.Column
	settings  func() settingspec.Updates
	network   config.Updates
	version   string
	mailer    mailer.Sender
	bus       Publisher
	publicURL string
	log       *slog.Logger
	now       func() time.Time
	jitter    func() time.Duration
	helper    Helper
	factors   auth.FactorConfirmer
	limiter   ratelimit.Limiter
}

func NewService(o Options) (*Service, error) {
	if len(o.StateKey) < updatefeed.MinStateKeyBytes {
		return nil, fmt.Errorf("the update feed state key needs at least %d bytes", updatefeed.MinStateKeyBytes)
	}
	column, err := o.Values.Column(StateSpec())
	if err != nil {
		return nil, err
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	jitter := o.Jitter
	if jitter == nil {
		jitter = randomJitter
	}
	mail := o.Mailer
	if mail == nil {
		mail = mailer.Disabled{}
	}
	limiter := o.Limiter
	if limiter == nil {
		limiter = ratelimit.NewMemory(config.RateLimitTrackedKeys, now)
	}
	return &Service{
		helper: o.Helper, factors: o.Factors, limiter: limiter,
		db: o.DB, feed: o.Feed, stateKey: o.StateKey, state: column, settings: o.Settings, network: o.Network, version: o.Version, mailer: mail, bus: o.Bus,
		publicURL: o.PublicURL, log: o.Log, now: now, jitter: jitter,
	}, nil
}

func randomJitter() time.Duration {
	span := big.NewInt(int64(2 * config.UpdateCheckJitter))
	n, err := rand.Int(rand.Reader, span)
	if err != nil {
		return 0
	}
	return time.Duration(n.Int64()) - config.UpdateCheckJitter
}

var errStateMoved = errors.New("the stored update feed state changed during the check")

func clampSeconds(d time.Duration) int32 {
	return int32(min(max(int64(d/time.Second), math.MinInt32), math.MaxInt32))
}

type mode int

const (
	modeScheduled mode = iota
	modeManual
)

func (s *Service) Tick(ctx context.Context) error {
	if err := s.reportHelper(ctx); err != nil && ctx.Err() == nil {
		s.log.WarnContext(ctx, "the update helper result was not recorded", "error", err)
	}
	if !s.settings().Check {
		return nil
	}
	row, err := sqlc.New(s.db).GetUpdateFeedState(ctx)
	if err == nil && row.NextCheckAt != nil && s.now().Before(*row.NextCheckAt) {
		return nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("read the update feed state: %w", err)
	}
	_, err = s.run(ctx, modeScheduled)
	return err
}

func (s *Service) run(ctx context.Context, m mode) (bool, error) {
	conn, err := s.db.Acquire(ctx)
	if err != nil {
		return false, fmt.Errorf("acquire a connection for the update check: %w", err)
	}
	defer conn.Release()
	q := sqlc.New(conn)
	locked, err := q.TryUpdateCheckLock(ctx, config.UpdateCheckLockKey)
	if err != nil || !locked {
		return false, err
	}
	defer func() {
		released, unlockErr := q.ReleaseUpdateCheckLock(context.WithoutCancel(ctx), config.UpdateCheckLockKey)
		if unlockErr != nil || !released {
			_ = conn.Hijack().Close(context.WithoutCancel(ctx))
		}
	}()
	return s.checkLocked(ctx, q, m)
}

func (s *Service) openState(ctx context.Context, row sqlc.GetUpdateFeedStateRow) (updatefeed.State, bool) {
	if len(row.StateSealed) == 0 {
		return updatefeed.State{}, false
	}
	plain, err := s.state.Open(ctx, keys.InstanceOwner(), stateContext(row.Id), row.StateSealed)
	if err != nil {
		s.log.WarnContext(ctx, "the stored update feed state cannot be opened; the feed is verified again from the built-in root")
		return updatefeed.State{}, true
	}
	defer clear(plain)
	state, err := decodeState(plain, s.stateKey)
	if err != nil {
		s.log.WarnContext(ctx, "the stored update feed state is not valid; the feed is verified again from the built-in root")
		return updatefeed.State{}, true
	}
	return state, false
}

func (s *Service) sealState(ctx context.Context, q *sqlc.Queries, id uuid.UUID, state updatefeed.State) ([]byte, error) {
	plain, err := encodeState(state, s.stateKey)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return s.state.SealIn(ctx, q, keys.InstanceOwner(), stateContext(id), plain)
}

func (s *Service) checkLocked(ctx context.Context, q *sqlc.Queries, m mode) (bool, error) {
	if err := q.EnsureUpdateFeedState(ctx); err != nil {
		return false, fmt.Errorf("create the update feed state: %w", err)
	}
	row, err := q.GetUpdateFeedState(ctx)
	if err != nil {
		return false, fmt.Errorf("read the update feed state: %w", err)
	}
	now := s.now().UTC()
	switch {
	case m == modeScheduled && row.NextCheckAt != nil && now.Before(*row.NextCheckAt):
		return false, nil
	case m == modeManual && row.CheckedAt != nil && now.Sub(*row.CheckedAt) < config.UpdateManualCooldown:
		return false, nil
	}
	state, reset := s.openState(ctx, row)
	if reset {
		s.noteReset(ctx, q, row, now)
	}
	if m == modeManual {
		state.ETag = ""
	}
	checkCtx, cancel := context.WithTimeout(ctx, config.UpdateCheckTimeout)
	defer cancel()
	result, err := s.refresh(checkCtx, state)
	if err == nil {
		err = s.accept(checkCtx, q, row, result, now)
	}
	switch {
	case err == nil:
		return true, nil
	case ctx.Err() != nil:
		return true, ctx.Err()
	case errors.Is(err, errStateMoved):
		s.log.WarnContext(ctx, "another instance saved a newer update feed state first; this result was dropped")
		return true, nil
	default:
		return true, s.fail(ctx, q, row, err, now)
	}
}

func (s *Service) noteReset(ctx context.Context, q *sqlc.Queries, row sqlc.GetUpdateFeedStateRow, now time.Time) {
	if row.StateResetAt != nil {
		return
	}
	if err := q.MarkUpdateStateReset(ctx, &now); err != nil {
		s.log.WarnContext(ctx, "the update feed state reset was not recorded", "error", err)
		return
	}
	s.publish(ctx, eventbus.SystemUpdatesStateReset, nil, nil)
}

func (s *Service) nextCheck(now time.Time) time.Time {
	return now.Add(config.UpdateCheckEvery + s.jitter())
}

func (s *Service) accept(ctx context.Context, q *sqlc.Queries, row sqlc.GetUpdateFeedStateRow, res updatefeed.Result, now time.Time) error {
	if res.Unchanged {
		return q.SaveUnchangedUpdateFeedState(ctx, sqlc.SaveUnchangedUpdateFeedStateParams{
			VerifiedAt: &now, CheckedAt: &now, NextCheckAt: ptr(s.nextCheck(now)),
		})
	}
	var latest []byte
	var rel *updatefeed.Release
	version, found := updatefeed.NewestRelease(res.Targets, s.settings().Channel)
	if found {
		r, err := s.release(ctx, version, res.Targets)
		if err != nil {
			return err
		}
		if latest, err = json.Marshal(r); err != nil {
			return fmt.Errorf("encode the release: %w", err)
		}
		rel = &r
	}
	sealed, err := s.sealState(ctx, q, row.Id, res.State)
	if err != nil {
		return err
	}
	expires := res.State.TimestampExpires.UTC()
	saved, err := q.SaveVerifiedUpdateFeedState(ctx, sqlc.SaveVerifiedUpdateFeedStateParams{
		OldStateSealed: row.StateSealed, StateSealed: sealed, TimestampExpiresAt: &expires, VerifiedAt: &now, CheckedAt: &now, NextCheckAt: ptr(s.nextCheck(now)),
		ClockSkewSeconds: clampSeconds(res.ClockSkew), ClockSkewed: res.ClockSkewed, LatestVersion: version, LatestRelease: latest,
	})
	if err != nil {
		return fmt.Errorf("save the update feed state: %w", err)
	}
	if saved == 0 {
		return errStateMoved
	}
	if rel != nil {
		s.announce(ctx, q, row, *rel)
	}
	return nil
}

func (s *Service) fail(ctx context.Context, q *sqlc.Queries, row sqlc.GetUpdateFeedStateRow, cause error, now time.Time) error {
	code := updatefeed.Code(cause)
	wait := min(max(updatefeed.RetryAfter(cause), config.UpdateFailureBackoff), config.UpdateFailureBackoffMax)
	if err := q.SaveFailedUpdateFeedCheck(ctx, sqlc.SaveFailedUpdateFeedCheckParams{
		CheckedAt: &now, NextCheckAt: ptr(now.Add(wait)), ErrorCode: code,
	}); err != nil {
		return fmt.Errorf("save the failed update check: %w", err)
	}
	s.log.WarnContext(ctx, "the update feed was not accepted", "code", code)
	if row.LastErrorCode != code {
		s.publish(ctx, eventbus.SystemUpdatesCheckFailed, nil, map[string]string{"Reason": code})
	}
	return nil
}

func (s *Service) publishStrict(ctx context.Context, name string, actor *uuid.UUID, data map[string]string) error {
	err := s.bus.Publish(ctx, eventbus.Event{Name: name, Payload: eventbus.Audited{
		ActorUserID: actor, TargetType: targetUpdates, TargetID: targetUpdates, IP: auth.RequestMetaFrom(ctx).IPString(), Data: data,
	}})
	if err != nil {
		return fmt.Errorf("record the update event %s: %w", name, err)
	}
	return nil
}

func (s *Service) publish(ctx context.Context, name string, actor *uuid.UUID, data map[string]string) {
	if err := s.publishStrict(ctx, name, actor, data); err != nil {
		s.log.WarnContext(ctx, "an update event was not recorded", "event", name, "error", err)
	}
}

func (s *Service) newer(version string) bool {
	c, err := updatefeed.CompareVersions(version, s.version)
	return err == nil && c > 0
}

func (s *Service) announce(ctx context.Context, q *sqlc.Queries, row sqlc.GetUpdateFeedStateRow, rel updatefeed.Release) {
	if !s.newer(rel.Version) {
		return
	}
	if row.LatestVersion != rel.Version {
		s.publish(ctx, eventbus.SystemUpdatesAvailable, nil, map[string]string{"Version": rel.Version, eventbus.SeverityKey: rel.Security.Severity})
	}
	if rel.Security.Severity != "none" && row.NotifiedVersion != rel.Version {
		s.mailOwners(ctx, q, rel)
	}
}

func (s *Service) Check(ctx context.Context) (models.Status, error) {
	p, err := owner(ctx)
	if err != nil {
		return models.Status{}, err
	}
	if !s.settings().Check {
		return models.Status{}, apperrors.UpdateCheckOff()
	}
	ran, err := s.run(ctx, modeManual)
	if err != nil {
		return models.Status{}, err
	}
	if !ran {
		return models.Status{}, apperrors.RateLimited(config.UpdateManualCooldown)
	}
	s.publish(ctx, eventbus.SystemUpdatesCheckRequested, &p.UserID, nil)
	return s.status(ctx)
}

func owner(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return auth.Principal{}, apperrors.Unauthenticated()
	}
	if !p.InstanceOwner || p.ViaToken() {
		return auth.Principal{}, apperrors.Forbidden()
	}
	return p, nil
}

func (s *Service) Status(ctx context.Context) (models.Status, error) {
	if _, err := owner(ctx); err != nil {
		return models.Status{}, err
	}
	return s.status(ctx)
}

func (s *Service) status(ctx context.Context) (models.Status, error) {
	cfg := s.settings()
	out := models.Status{
		Enabled: cfg.Check, Policy: cfg.Policy, EffectivePolicy: cfg.EffectivePolicy(), Window: cfg.Window, Channel: cfg.Channel,
		Mirror: s.network.Mirror(), Proxy: s.network.Proxy != nil, CurrentVersion: s.version, Apply: s.applyView(),
	}
	row, err := sqlc.New(s.db).GetUpdateFeedState(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return models.Status{}, fmt.Errorf("read the update feed state: %w", err)
	}
	now := s.now().UTC()
	out.CheckedAt, out.VerifiedAt, out.NextCheckAt, out.TimestampExpiresAt = row.CheckedAt, row.VerifiedAt, row.NextCheckAt, row.TimestampExpiresAt
	out.StateReset = row.StateResetAt != nil
	out.LastErrorCode, out.ClockSkewed, out.ClockSkewSeconds = row.LastErrorCode, row.ClockSkewed, row.ClockSkewSeconds
	out.Expired = row.LastErrorCode == updatefeed.CodeExpired || (row.TimestampExpiresAt != nil && now.After(*row.TimestampExpiresAt))
	out.Stale = cfg.Check && ((row.VerifiedAt == nil && row.CheckedAt != nil) || (row.VerifiedAt != nil && now.Sub(*row.VerifiedAt) > config.UpdateStaleAfter))
	if len(row.LatestRelease) > 0 {
		rel, err := updatefeed.ParseRelease(row.LatestRelease)
		if err == nil {
			out.Latest = &rel
			out.Available = s.newer(rel.Version)
		}
	}
	return out, nil
}

func (s *Service) Facts(ctx context.Context) (installer.FeedFacts, bool) {
	status, err := s.status(ctx)
	if err != nil {
		return installer.FeedFacts{}, false
	}
	return installer.FeedFacts{
		Enabled: status.Enabled, Checked: status.CheckedAt != nil, ErrorCode: status.LastErrorCode, Stale: status.Stale,
		Expired: status.Expired, ClockSkewed: status.ClockSkewed, StateReset: status.StateReset,
	}, true
}
