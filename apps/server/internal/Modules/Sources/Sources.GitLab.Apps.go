package sources

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
	"github.com/Khaymah/dhow/internal/logging"
)

const (
	groupGitLab = "gitlab"
	clientIDMax = 512
)

func (s *Service) applicationOf(id uuid.UUID, base, clientID string, created, updated time.Time) models.GitLabApplication {
	return models.GitLabApplication{
		ID: id, BaseURL: base, ClientID: clientID, RedirectURI: s.redirectURI(), CreatedAt: created, UpdatedAt: updated,
	}
}

func (s *Service) ListGitLabApplications(ctx context.Context) ([]models.GitLabApplication, error) {
	rows, err := s.queries().ListGitLabApplications(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]models.GitLabApplication, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.applicationOf(r.Id, r.BaseUrl, r.ClientId, r.CreatedAt, r.UpdatedAt))
	}
	return out, nil
}

func (s *Service) GitLabChoices(ctx context.Context) ([]models.GitLabChoice, error) {
	apps, err := s.ListGitLabApplications(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]models.GitLabChoice, 0, len(apps))
	for _, a := range apps {
		out = append(out, models.GitLabChoice{BaseURL: a.BaseURL, RedirectURI: a.RedirectURI})
	}
	return out, nil
}

func checkApplication(in models.GitLabApplicationInput) (gitlabBase, string, string, *apperrors.AppError) {
	base, ae := normalizeBase(in.BaseURL)
	if ae != nil {
		return gitlabBase{}, "", "", ae
	}
	clientID, secret := strings.TrimSpace(in.ClientID), in.ClientSecret
	if clientID == "" || len(clientID) > clientIDMax || strings.ContainsFunc(clientID, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return gitlabBase{}, "", "", invalid(fieldClient)
	}
	if secret == "" || len(secret) > clientSecretMax || strings.ContainsFunc(secret, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return gitlabBase{}, "", "", invalid(fieldCredential)
	}
	return base, clientID, secret, nil
}

func (s *Service) SaveGitLabApplication(ctx context.Context, in models.GitLabApplicationInput) (models.GitLabApplication, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.GitLabApplication{}, err
	}
	base, clientID, secret, ae := checkApplication(in)
	if ae != nil {
		return models.GitLabApplication{}, ae
	}
	var out models.GitLabApplication
	err = dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		id, err := q.LockGitLabApplication(ctx, base.URL)
		exists := err == nil
		if errors.Is(err, pgx.ErrNoRows) {
			if id, err = uuid.NewV7(); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		sealed, err := s.gitlabSecrets.SealIn(ctx, q, keys.InstanceOwner(), sealContext(contextGitLabApp, id), []byte(secret))
		if err != nil {
			return err
		}
		now := s.now()
		if exists {
			row, err := q.UpdateGitLabApplication(ctx, sqlc.UpdateGitLabApplicationParams{ID: id, ClientID: clientID, ClientSecretSealed: sealed, Now: now})
			out = s.applicationOf(row.Id, row.BaseUrl, row.ClientId, row.CreatedAt, row.UpdatedAt)
			return err
		}
		row, err := q.InsertGitLabApplication(ctx, sqlc.InsertGitLabApplicationParams{
			ID: id, BaseUrl: base.URL, ClientID: clientID, ClientSecretSealed: sealed, CreatedByUserID: p.UserID, Now: now,
		})
		out = s.applicationOf(row.Id, row.BaseUrl, row.ClientId, row.CreatedAt, row.UpdatedAt)
		return err
	})
	if err != nil {
		return models.GitLabApplication{}, err
	}
	return out, s.auditGitLabApplication(ctx, p, "ClientId,ClientSecret")
}

func (s *Service) RemoveGitLabApplication(ctx context.Context, id uuid.UUID) error {
	p, err := principalOf(ctx)
	if err != nil {
		return err
	}
	if _, err := s.queries().RemoveGitLabApplication(ctx, sqlc.RemoveGitLabApplicationParams{ID: id, Now: s.now()}); errors.Is(err, pgx.ErrNoRows) {
		return apperrors.GitLabAppNotRegistered()
	} else if err != nil {
		return err
	}
	return s.auditGitLabApplication(ctx, p, "Removed")
}

func (s *Service) auditGitLabApplication(ctx context.Context, p auth.Principal, fields string) error {
	actor := p.UserID
	return s.bus.Publish(ctx, eventbus.Event{Name: eventbus.SystemSettingsChanged, Payload: eventbus.Audited{
		ActorUserID: &actor, TargetType: targetSettings, TargetID: groupGitLab, IP: auth.RequestMetaFrom(ctx).IPString(),
		Data: map[string]string{"Group": groupGitLab, "Fields": fields, "Version": "0"},
	}})
}

type gitlabApp struct {
	id       uuid.UUID
	clientID string
	secret   []byte
}

func (s *Service) gitlabApplication(ctx context.Context, base string) (gitlabApp, error) {
	row, err := s.queries().GetGitLabApplication(ctx, base)
	if errors.Is(err, pgx.ErrNoRows) {
		return gitlabApp{}, apperrors.GitLabAppNotRegistered()
	}
	if err != nil {
		return gitlabApp{}, err
	}
	secret, err := s.gitlabSecrets.Open(ctx, keys.InstanceOwner(), sealContext(contextGitLabApp, row.Id), row.ClientSecretSealed)
	if err != nil {
		s.log.ErrorContext(ctx, "a gitlab application secret cannot be opened; check the keyring, then save the application again",
			"application_id", row.Id, "base_url", logging.UserValue(base))
		return gitlabApp{}, apperrors.GitLabAppNotRegistered()
	}
	return gitlabApp{id: row.Id, clientID: row.ClientId, secret: secret}, nil
}
