package updates

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	ratelimit "github.com/Khaymah/dhow/apps/server/internal/Core/RateLimit"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates/Models"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const limitApply = "update-apply"

func (s *Service) confirm(ctx context.Context, p auth.Principal, factor auth.Factor) error {
	state, err := sqlc.New(s.db).GetUserMfaState(ctx, p.UserID)
	if err != nil {
		return err
	}
	if !state.HasTotp && !state.HasPasskey {
		return apperrors.SettingsSecondFactorMissing()
	}
	return s.factors.ConfirmFactor(ctx, p, factor)
}

func (s *Service) helperReady() bool { return s.helper != nil && s.helper.Available() }

func (s *Service) Apply(ctx context.Context, version string, factor auth.Factor) (models.Status, error) {
	p, err := owner(ctx)
	if err != nil {
		return models.Status{}, err
	}
	if !s.settings().Check {
		return models.Status{}, apperrors.UpdateCheckOff()
	}
	if !s.helperReady() {
		return models.Status{}, apperrors.UpdateApplyUnavailable()
	}
	d, err := s.limiter.Take(ctx, ratelimit.Limit{Name: limitApply, Max: config.UpdateApplyPerWindow, Window: config.UpdateApplyWindow}, p.UserID.String())
	if err != nil {
		return models.Status{}, err
	}
	if err := d.Err(); err != nil {
		return models.Status{}, err
	}
	if err := s.confirm(ctx, p, factor); err != nil {
		return models.Status{}, err
	}
	if err := s.verifiedNewest(ctx, version); err != nil {
		return models.Status{}, err
	}
	if err := s.ensureIdle(); err != nil {
		return models.Status{}, err
	}
	if err := s.reportHelper(ctx); err != nil {
		return models.Status{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return models.Status{}, fmt.Errorf("make a request id: %w", err)
	}
	q := sqlc.New(s.db)
	if err := q.RecordUpdateHelperRequest(ctx, id.String()); err != nil {
		return models.Status{}, fmt.Errorf("record the update request: %w", err)
	}
	if err := s.helper.Submit(NewRequest(id.String(), version, s.now())); err != nil {
		dropErr := q.DropUpdateHelperRequest(ctx, id.String())
		if errors.Is(err, ErrRequestWaiting) {
			return models.Status{}, errors.Join(apperrors.UpdateInProgress(), dropErr)
		}
		return models.Status{}, errors.Join(fmt.Errorf("write the update request: %w", err), dropErr)
	}
	s.publish(ctx, eventbus.SystemUpdatesApplyRequested, &p.UserID, map[string]string{"Version": version, "From": s.version, "RequestId": id.String()})
	return s.status(ctx)
}

func (s *Service) verifiedNewest(ctx context.Context, version string) error {
	row, err := sqlc.New(s.db).GetUpdateFeedState(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.UpdateNotAvailable()
	}
	if err != nil {
		return fmt.Errorf("read the update feed state: %w", err)
	}
	now := s.now().UTC()
	if row.VerifiedAt == nil || row.TimestampExpiresAt == nil || now.After(*row.TimestampExpiresAt) || row.LastErrorCode == updatefeed.CodeExpired {
		return apperrors.UpdateNotAvailable()
	}
	rel, err := updatefeed.ParseRelease(row.LatestRelease)
	if err != nil || rel.Version != version || row.LatestVersion != version || !s.newer(version) {
		return apperrors.UpdateNotAvailable()
	}
	return nil
}

func (s *Service) ensureIdle() error {
	waiting, err := s.helper.Waiting()
	if err != nil {
		return fmt.Errorf("look for a waiting update request: %w", err)
	}
	if waiting {
		return apperrors.UpdateInProgress()
	}
	st, found, err := s.helper.Status()
	if err != nil {
		s.log.Warn("the update helper status could not be read", "error", err)
		return nil
	}
	if found && st.Result == resultRunning && s.now().Sub(st.StartedAt) < config.UpdateRunningFor {
		return apperrors.UpdateInProgress()
	}
	return nil
}

func (s *Service) applyView() models.Apply {
	out := models.Apply{Mode: models.ApplyManual, State: models.ApplyIdle, Commands: []string{}, RollbackCommand: RollbackCommand}
	if !s.helperReady() {
		return out
	}
	out.Mode = models.ApplyNative
	waiting, err := s.helper.Waiting()
	if err != nil {
		s.log.Warn("the update request file could not be looked at", "error", err)
	}
	st, found, err := s.helper.Status()
	if err != nil {
		s.log.Warn("the update helper status could not be read", "error", err)
	}
	if found {
		fillFromHelper(&out, st)
	}
	if waiting && out.State != models.ApplyRunning {
		out.State = models.ApplyPending
	}
	return out
}

func fillFromHelper(out *models.Apply, st HelperStatus) {
	out.Step, out.From, out.To, out.Code, out.DatabaseRestored = st.Step, st.From, st.To, st.Code, st.DatabaseRestored
	out.Commands = commandsFor(st.Result)
	if !st.StartedAt.IsZero() {
		started := st.StartedAt.UTC()
		out.StartedAt = &started
	}
	if !st.FinishedAt.IsZero() {
		finished := st.FinishedAt.UTC()
		out.FinishedAt = &finished
	}
	switch st.Result {
	case resultRunning:
		out.State = models.ApplyRunning
	case resultOK:
		out.State = models.ApplySucceeded
		if out.FinishedAt != nil {
			until := out.FinishedAt.Add(RollbackKeep)
			out.RollbackUntil = &until
		}
	case resultFailed:
		out.State = models.ApplyFailed
	case resultRolledBack:
		out.State = models.ApplyRolledBack
	case resultNeedsAttention:
		out.State = models.ApplyNeedsAttention
	}
}

var attentionCommands = []string{"sudo dhow-server update recover --manual", "sudo dhow-server update status", "sudo journalctl -u dhow-update"}

func commandsFor(result string) []string {
	if result == resultNeedsAttention {
		return append([]string{}, attentionCommands...)
	}
	return []string{}
}

var reportEvents = map[string]string{
	resultOK:             eventbus.SystemUpdatesApplied,
	resultFailed:         eventbus.SystemUpdatesFailed,
	resultRolledBack:     eventbus.SystemUpdatesRolledBack,
	resultNeedsAttention: eventbus.SystemUpdatesNeedsAttention,
}

func (s *Service) reportHelper(ctx context.Context) error {
	if !s.helperReady() {
		return nil
	}
	st, found, err := s.helper.Status()
	if err != nil || !found || st.Result == resultRunning || st.RequestId == "" {
		return err
	}
	name, ok := reportEvents[st.Result]
	if !ok {
		return nil
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin the update report: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := sqlc.New(tx)
	claimed, err := q.ClaimUpdateHelperReport(ctx, st.RequestId)
	if err != nil {
		return fmt.Errorf("claim the update report: %w", err)
	}
	if claimed == 0 {
		return nil
	}
	if st.Result == resultRolledBack || st.Result == resultNeedsAttention || st.Result == resultFailed {
		s.mailHelperFailure(ctx, q, st)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit the update report: %w", err)
	}
	data := map[string]string{"From": st.From, "To": st.To, "Reason": st.Code, "RequestId": st.RequestId}
	if st.DatabaseRestored {
		data["DatabaseRestored"] = "true"
	}
	s.publish(ctx, name, nil, data)
	return nil
}
