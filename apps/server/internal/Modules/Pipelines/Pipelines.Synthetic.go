package pipelines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	deployments "github.com/Khaymah/dhow/apps/server/internal/Core/Deployments"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	"github.com/Khaymah/dhow/internal/gitref"
	"github.com/Khaymah/dhow/internal/jobspec"
)

const (
	triggerCheck       = "check"
	triggerRollback    = "rollback"
	syntheticPath      = "synthetic:"
	syntheticJobKey    = "check"
	defaultBranchValue = "main"
	automaticActor     = "dhow"
)

var _ deployments.Synthetic = (*Service)(nil)

func quoted(v string) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return `""`
	}
	return string(raw)
}

func syntheticSource(image, environment, target string) []byte {
	var b strings.Builder
	b.WriteString("version: 1\non:\n  api: {}\njobs:\n  " + syntheticJobKey + ":\n")
	fmt.Fprintf(&b, "    environment: %s\n    steps:\n      - uses: %s\n        with:\n          target: %s\n          %s: %s\n",
		quoted(environment), quoted(image), quoted(target), jobspec.TargetModeInput, jobspec.TargetModeCheck)
	return []byte(b.String())
}

func (s *Service) syntheticRef(ctx context.Context, q *sqlc.Queries, req deployments.SyntheticRequest, project sqlc.GetRunProjectRow) (string, error) {
	ref, err := q.LatestEnvironmentRef(ctx, sqlc.LatestEnvironmentRefParams{EnvironmentID: req.EnvironmentID, OrganizationID: req.OrganizationID})
	if err == nil {
		return ref, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	branch := project.DefaultBranch.String
	if branch == "" {
		branch = defaultBranchValue
	}
	return gitref.PrefixBranch + branch, nil
}

func syntheticPrincipal(ctx context.Context, req deployments.SyntheticRequest) (auth.Principal, error) {
	if req.Automatic {
		return auth.Principal{Name: automaticActor}, nil
	}
	return principalOf(ctx)
}

func (s *Service) StartSynthetic(ctx context.Context, req deployments.SyntheticRequest) (deployments.SyntheticRun, error) {
	p, err := syntheticPrincipal(ctx, req)
	if err != nil {
		return deployments.SyntheticRun{}, err
	}
	trigger, source, err := s.syntheticSourceOf(req)
	if err != nil {
		return deployments.SyntheticRun{}, err
	}
	if err := s.requireActiveProject(ctx, req); err != nil {
		return deployments.SyntheticRun{}, err
	}
	digest := sha256.Sum256(source)
	var run sqlc.PipelineRun
	existing := false
	err = s.inTx(ctx, func(q *sqlc.Queries) error {
		if err := q.LockCheckRequests(ctx, req.ProjectID.String()+"/"+hex.EncodeToString(digest[:])); err != nil {
			return err
		}
		found, err := s.findActive(ctx, q, trigger, req, source)
		if err == nil {
			run, existing = found, true
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !req.Automatic {
			if err := s.chargeCheck(ctx, req.ProjectID, p.UserID); err != nil {
				return err
			}
		}
		project, err := q.GetRunProject(ctx, sqlc.GetRunProjectParams{ProjectID: req.ProjectID, OrganizationID: req.OrganizationID})
		if err != nil {
			return err
		}
		ref, err := s.syntheticRef(ctx, q, req, project)
		if err != nil {
			return err
		}
		number, err := q.NextRunNumber(ctx, project.Id)
		if err != nil {
			return err
		}
		run, err = q.InsertSyntheticRun(ctx, sqlc.InsertSyntheticRunParams{
			OrganizationID: req.OrganizationID, ProjectID: project.Id, Number: number, Trigger: trigger, Ref: ref, Actor: text(p.Name),
			DefinitionPath: syntheticPath + trigger, DefinitionSource: text(string(source)), DefinitionDigest: digest[:], TriggeredByUserID: userRef(p.UserID),
		})
		return err
	})
	if err != nil {
		return deployments.SyntheticRun{}, err
	}
	if !existing {
		s.auditByUser(ctx, eventbus.RunCreated, run, p)
	}
	return deployments.SyntheticRun{RunID: run.Id, Number: run.Number, Existing: existing}, nil
}

func (s *Service) syntheticSourceOf(req deployments.SyntheticRequest) (string, []byte, error) {
	switch req.Kind {
	case deployments.SyntheticCheck:
		if s.deployImage == "" {
			return "", nil, apperrors.TargetCheckUnavailable()
		}
		return triggerCheck, syntheticSource(s.deployImage, req.EnvironmentName, req.TargetName), nil
	case deployments.SyntheticRollback:
		if s.deployImage == "" {
			return "", nil, apperrors.RollbackUnavailable()
		}
		return triggerRollback, rollbackSource(s.deployImage, req), nil
	default:
		return "", nil, errors.New("this kind of synthetic run is not supported")
	}
}

func (s *Service) findActive(ctx context.Context, q *sqlc.Queries, trigger string, req deployments.SyntheticRequest, source []byte) (sqlc.PipelineRun, error) {
	if trigger == triggerRollback {
		return q.FindActiveRollbackRun(ctx, sqlc.FindActiveRollbackRunParams{
			ProjectID: req.ProjectID, OrganizationID: req.OrganizationID, DefinitionSource: text(string(source)),
		})
	}
	return q.FindActiveCheckRun(ctx, sqlc.FindActiveCheckRunParams{
		ProjectID: req.ProjectID, OrganizationID: req.OrganizationID, DefinitionSource: text(string(source)),
	})
}

func (s *Service) requireActiveProject(ctx context.Context, req deployments.SyntheticRequest) error {
	project, err := s.queries().GetRunProject(ctx, sqlc.GetRunProjectParams{ProjectID: req.ProjectID, OrganizationID: req.OrganizationID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return apperrors.NotFound()
	case err != nil:
		return err
	case project.State != projectActive:
		return apperrors.ProjectArchived()
	}
	return nil
}
