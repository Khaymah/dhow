package environments

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	deployments "github.com/Khaymah/dhow/apps/server/internal/Core/Deployments"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

const (
	retryAttempt   = 2
	automaticValue = "automatic"
)

type RecoveryResult struct {
	Probed  int
	Retried int
}

func (r RecoveryResult) Total() int { return r.Probed + r.Retried }

func (s *Service) RunRecovery(ctx context.Context) {
	ticker := time.NewTicker(config.RecoveryInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		res, err := s.Recover(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			s.log.ErrorContext(ctx, "release recovery pass failed", "error", err)
		case res.Total() > 0:
			s.log.InfoContext(ctx, "release recovery pass", "probed", res.Probed, "rollback_retried", res.Retried)
		}
	}
}

func (s *Service) Recover(ctx context.Context) (RecoveryResult, error) {
	var out RecoveryResult
	if s.synthetic == nil {
		return out, nil
	}
	var err error
	if out.Probed, err = s.probeUnknownReleases(ctx); err != nil {
		return out, fmt.Errorf("probe the releases left unknown: %w", err)
	}
	if out.Retried, err = s.retryFailedRollbacks(ctx); err != nil {
		return out, fmt.Errorf("retry the failed rollbacks: %w", err)
	}
	return out, nil
}

func (s *Service) probeUnknownReleases(ctx context.Context) (int, error) {
	now := s.now()
	lockExpired, retry := now.Add(-config.ProbeLockExpiry), now.Add(-config.ProbeRetryAfter)
	rows, err := s.queries().ClaimUnknownReleaseProbes(ctx, sqlc.ClaimUnknownReleaseProbesParams{
		LockExpiredBefore: &lockExpired, RetryBefore: &retry, MaxAttempts: config.ProbeMaxAttempts, Batch: config.RecoveryBatch, Now: &now,
	})
	if err != nil {
		return 0, err
	}
	started := 0
	for _, row := range rows {
		run, err := s.synthetic.StartSynthetic(ctx, deployments.SyntheticRequest{
			OrganizationID: row.OrganizationId, ProjectID: row.ProjectId, EnvironmentID: row.EnvironmentId, EnvironmentName: row.EnvironmentName,
			TargetName: row.TargetName, Kind: deployments.SyntheticCheck, Automatic: true,
		})
		if err != nil {
			s.log.ErrorContext(ctx, "the automatic check of a release left unknown could not start", "release_id", row.ReleaseId, "attempt", row.ProbeAttempts, "error", err.Error())
			continue
		}
		started++
		s.auditAutomatic(ctx, eventbus.DeploymentTargetCheckRequested, row.OrganizationId, row.TargetId, run.RunID, map[string]string{
			"ProjectId": row.ProjectId.String(), "Environment": row.EnvironmentName, "Name": row.TargetName, "ReleaseId": row.ReleaseId,
			"Number": strconv.Itoa(int(row.ProbeAttempts)),
		})
	}
	return started, nil
}

func (s *Service) retryFailedRollbacks(ctx context.Context) (int, error) {
	now := s.now()
	retry, window := now.Add(-config.RollbackRetryAfter), now.Add(-config.RollbackRetryWindow)
	rows, err := s.queries().ClaimRollbackRetries(ctx, sqlc.ClaimRollbackRetriesParams{
		RetryBefore: &retry, WindowStart: &window, Batch: config.RecoveryBatch, Now: &now,
	})
	if err != nil {
		return 0, err
	}
	started := 0
	for _, row := range rows {
		if err := s.retryRollback(ctx, row); err != nil {
			s.log.ErrorContext(ctx, "the automatic retry of a failed rollback could not start", "release_id", row.ReleaseId, "error", err.Error())
			continue
		}
		started++
	}
	return started, nil
}

func (s *Service) retryRollback(ctx context.Context, row sqlc.ClaimRollbackRetriesRow) error {
	rel, err := s.queries().GetRelease(ctx, sqlc.GetReleaseParams{TargetID: row.TargetId, ReleaseID: row.RestoredReleaseId.String, OrganizationID: row.OrganizationId})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !s.rollbackEligible(rel)) {
		return errors.New("the release to restore is no longer a successful deploy")
	}
	if err != nil {
		return err
	}
	if err := s.rollbackStillAllowed(ctx, row); err != nil {
		return err
	}
	health, err := healthInputsOf(row.HealthInputs)
	if err != nil {
		return err
	}
	run, err := s.synthetic.StartSynthetic(ctx, deployments.SyntheticRequest{
		OrganizationID: row.OrganizationId, ProjectID: row.ProjectId, EnvironmentID: row.EnvironmentId, EnvironmentName: row.EnvironmentName,
		TargetName: row.TargetName, Kind: deployments.SyntheticRollback, ReleaseID: rel.ReleaseId, HealthInputs: health, Automatic: true,
	})
	if err != nil {
		return err
	}
	s.auditAutomatic(ctx, eventbus.DeploymentRollbackRequested, row.OrganizationId, row.TargetId, run.RunID, map[string]string{
		"ProjectId": row.ProjectId.String(), "Environment": row.EnvironmentName, "Name": row.TargetName, "ReleaseId": rel.ReleaseId,
		"From": row.ReleaseId, "Number": strconv.Itoa(retryAttempt), eventbus.SeverityKey: eventbus.SeverityHigh,
	})
	return nil
}

var errRollbackActorLost = errors.New("the user who asked for the rollback can no longer roll back")

func (s *Service) rollbackStillAllowed(ctx context.Context, row sqlc.ClaimRollbackRetriesRow) error {
	if row.TriggeredByUserId == nil {
		return errRollbackActorLost
	}
	actor, err := s.queries().GetRollbackActor(ctx, sqlc.GetRollbackActorParams{
		UserID: *row.TriggeredByUserId, OrganizationID: row.OrganizationId, ProjectID: &row.ProjectId,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errRollbackActorLost
	}
	if err != nil {
		return err
	}
	role, ok := policy.ParseRole(actor.Role)
	if !ok {
		return errRollbackActorLost
	}
	bindings := make([]policy.Role, 0, len(actor.Bindings))
	for _, raw := range actor.Bindings {
		if r, ok := policy.ParseRole(raw); ok {
			bindings = append(bindings, r)
		}
	}
	subject := policy.Subject{UserID: *row.TriggeredByUserId, Memberships: []policy.Membership{{OrganizationID: row.OrganizationId, Role: role}}}
	resource := policy.Resource{OrganizationID: row.OrganizationId, ProjectID: row.ProjectId, ProjectBindings: bindings}
	if !policy.Can(subject, policy.DeploymentRollback, resource) {
		return errRollbackActorLost
	}
	return nil
}

func (s *Service) auditAutomatic(ctx context.Context, name string, org, target, run uuid.UUID, data map[string]string) {
	data["RunId"], data["Trigger"] = run.String(), automaticValue
	if err := s.bus.Publish(ctx, eventbus.Event{Name: name, Payload: eventbus.Audited{
		OrganizationIDs: []uuid.UUID{org}, TargetType: targetCheck, TargetID: target.String(), Data: data,
	}}); err != nil {
		s.log.ErrorContext(ctx, "the audit entry of an automatic recovery run could not be written", "run_id", run.String(), "error", err.Error())
	}
}
