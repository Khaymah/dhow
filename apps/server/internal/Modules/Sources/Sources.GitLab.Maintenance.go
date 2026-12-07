package sources

import (
	"context"
	"time"

	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

const flowRetention = time.Hour

func (s *Service) maintainGitLab(ctx context.Context) {
	if _, err := s.queries().ExpireGitLabFlows(ctx, sqlc.ExpireGitLabFlowsParams{Before: s.now().Add(-flowRetention), Now: s.now()}); err != nil && ctx.Err() == nil {
		s.log.ErrorContext(ctx, "expired gitlab sign-in steps could not be cleared; the next pass retries", "error", err)
	}
	res, err := s.RenewGitLabTokens(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		s.log.ErrorContext(ctx, "gitlab project tokens could not be checked for renewal; the next pass retries", "error", err)
	case res.Renewed > 0:
		s.log.InfoContext(ctx, "gitlab project tokens renewed", "renewed", res.Renewed)
	}
}
