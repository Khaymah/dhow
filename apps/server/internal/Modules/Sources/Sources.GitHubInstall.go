package sources

import (
	"context"
	"errors"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
)

const (
	uniqueViolation = "23505"
	fieldState      = "State"
)

const (
	accountUser         = "User"
	accountOrganization = "Organization"
)

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == uniqueViolation
}

func requestIP(ctx context.Context) string { return auth.RequestMetaFrom(ctx).IPString() }

func githubFailure(err error, refused *apperrors.AppError) error {
	var limited *RateLimitedError
	var app *apperrors.AppError
	switch {
	case errors.As(err, &app):
		return app
	case errors.As(err, &limited):
		return apperrors.RateLimited(limited.RetryAfter)
	case errors.Is(err, ErrGitHubDenied), errors.Is(err, ErrGitHubRejected), errors.Is(err, ErrGitHubNotFound):
		return refused
	default:
		return apperrors.GitHubRequestFailed(err)
	}
}

func connectionOf(row sqlc.GitConnection) models.GitConnection {
	c := models.GitConnection{
		ID: row.Id, OrganizationID: row.OrganizationId, Provider: row.Provider, State: row.State, CreatedAt: row.CreatedAt,
		AccountLogin: row.AccountLogin.String,
	}
	if row.InstallationId.Valid {
		c.InstallationID = row.InstallationId.Int64
	}
	return c
}

func (s *Service) auditConnection(
	ctx context.Context, name string, actor *uuid.UUID, org, connection uuid.UUID, data map[string]string,
) error {
	return s.bus.Publish(ctx, eventbus.Event{Name: name, Payload: eventbus.Audited{
		OrganizationIDs: []uuid.UUID{org}, ActorUserID: actor, TargetType: "git_connection", TargetID: connection.String(),
		IP: requestIP(ctx), Data: data,
	}})
}

func (s *Service) StartGitHubInstall(ctx context.Context, org uuid.UUID) (models.GitHubInstall, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.GitHubInstall{}, err
	}
	app, err := s.activeGitHubApp(ctx, s.queries())
	if err != nil {
		return models.GitHubInstall{}, err
	}
	state, expires, err := s.startFlow(ctx, s.queries(), flowInstall, p.UserID, &org)
	if err != nil {
		return models.GitHubInstall{}, err
	}
	target := s.github.api.web + "/apps/" + url.PathEscape(app.Slug) + "/installations/new?state=" + url.QueryEscape(state)
	return models.GitHubInstall{InstallURL: target, ExpiresAt: expires}, nil
}

func (s *Service) FinishGitHubInstall(ctx context.Context, org uuid.UUID, in models.InstallResult) (models.ConnectedGitConnection, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.ConnectedGitConnection{}, err
	}
	if in.InstallationID <= 0 {
		return models.ConnectedGitConnection{}, invalid("InstallationId")
	}
	if err := s.consumeFlow(ctx, s.queries(), flowInstall, in.State, p.UserID, &org); err != nil {
		return models.ConnectedGitConnection{}, err
	}
	app, err := s.activeGitHubApp(ctx, s.queries())
	if err != nil {
		return models.ConnectedGitConnection{}, err
	}
	found, err := s.userInstallation(ctx, app, in)
	if err != nil {
		return models.ConnectedGitConnection{}, err
	}
	if found.SuspendedAt != nil {
		return models.ConnectedGitConnection{}, apperrors.GitConnectionUnavailable()
	}
	out, err := s.bindInstallation(ctx, org, p.UserID, found)
	if err != nil || !out.Created {
		return out, err
	}
	data := map[string]string{"Provider": models.ProviderGitHub, "Name": out.Connection.AccountLogin}
	return out, s.auditConnection(ctx, eventbus.ProjectGitConnectionCreated, &p.UserID, org, out.Connection.ID, data)
}

func (s *Service) userInstallation(ctx context.Context, app sqlc.GitHubApp, in models.InstallResult) (ghInstallation, error) {
	secret, err := s.openGitHubClientSecret(ctx, app)
	if err != nil {
		return ghInstallation{}, err
	}
	defer clear(secret)
	token, err := s.github.api.userToken(ctx, app.ClientId, string(secret), in.Code)
	if err != nil {
		return ghInstallation{}, githubFailure(err, apperrors.GitHubSetupInvalid())
	}
	defer s.revokeUserToken(ctx, app.ClientId, string(secret), token)
	found, ok, err := s.github.api.hasUserInstallation(ctx, token, in.InstallationID)
	if err != nil {
		return ghInstallation{}, githubFailure(err, apperrors.GitHubSetupInvalid())
	}
	if !ok {
		return ghInstallation{}, apperrors.GitHubInstallationNotYours()
	}
	if err := s.proveAdministration(ctx, token, found); err != nil {
		return ghInstallation{}, err
	}
	return found, nil
}

func (s *Service) revokeUserToken(ctx context.Context, clientID, secret, token string) {
	if err := s.github.api.revokeUserToken(ctx, clientID, secret, token); err != nil {
		s.log.WarnContext(ctx, "the GitHub user token could not be revoked; it expires on its own", "error", err)
	}
}

func (s *Service) proveAdministration(ctx context.Context, token string, found ghInstallation) error {
	api := s.github.api
	administers := false
	var err error
	switch found.Account.Type {
	case accountUser:
		var id int64
		id, err = api.authenticatedUser(ctx, token)
		administers = err == nil && id > 0 && id == found.Account.ID
	case accountOrganization:
		administers, err = api.administersOrganization(ctx, token, found.Account.Login)
	}
	if errors.Is(err, ErrMembersPermission) {
		s.log.WarnContext(ctx, "the GitHub user token cannot read organization memberships; give the App the organization permission Members: read and accept it on the installation")
		return apperrors.GitHubMembersPermission()
	}
	if err != nil {
		return githubFailure(err, apperrors.GitHubInstallationNotYours())
	}
	if !administers {
		return apperrors.GitHubInstallationNotYours()
	}
	return nil
}

func (s *Service) bindInstallation(ctx context.Context, org, actor uuid.UUID, found ghInstallation) (models.ConnectedGitConnection, error) {
	var out models.ConnectedGitConnection
	err := dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		id := found.ID
		inserted, err := q.GitHubConnectionInsert(ctx, sqlc.GitHubConnectionInsertParams{
			OrganizationID: org, InstallationID: int8Of(id), AccountLogin: text(found.Account.Login), CreatedByUserID: actor, Now: s.now(),
		})
		if err == nil {
			out = models.ConnectedGitConnection{Connection: connectionOf(inserted), Created: true}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		existing, err := q.GitHubConnectionByInstallation(ctx, int8Of(id))
		if err != nil {
			return err
		}
		if existing.OrganizationId != org {
			return apperrors.GitHubInstallationTaken()
		}
		out = models.ConnectedGitConnection{Connection: connectionOf(existing)}
		return nil
	})
	return out, err
}

func (s *Service) ListGitConnections(ctx context.Context, org uuid.UUID) ([]models.GitConnection, error) {
	rows, err := s.queries().GitHubConnectionsList(ctx, org)
	if err != nil {
		return nil, err
	}
	out := make([]models.GitConnection, 0, len(rows))
	for _, r := range rows {
		out = append(out, connectionOf(r))
	}
	return out, nil
}

func (s *Service) RevokeGitConnection(ctx context.Context, org, id uuid.UUID) (models.GitConnection, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.GitConnection{}, err
	}
	row, err := s.queries().GitHubConnectionRevoke(ctx, sqlc.GitHubConnectionRevokeParams{ID: id, OrganizationID: org, Now: s.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return models.GitConnection{}, apperrors.NotFound()
	}
	if err != nil {
		return models.GitConnection{}, err
	}
	if row.InstallationId.Valid {
		s.github.drop(row.InstallationId.Int64)
	}
	data := map[string]string{"Provider": models.ProviderGitHub, "Reason": "revoked"}
	return connectionOf(row), s.auditConnection(ctx, eventbus.ProjectGitConnectionClosed, &p.UserID, org, id, data)
}

func (s *Service) connectionInstallation(ctx context.Context, q *sqlc.Queries, org, id uuid.UUID) (int64, error) {
	row, err := q.GitHubInstallationOfConnection(ctx, sqlc.GitHubInstallationOfConnectionParams{ID: id, OrganizationID: org})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, apperrors.NotFound()
	}
	if err != nil {
		return 0, err
	}
	if row.State != models.ConnectionActive || !row.InstallationId.Valid {
		return 0, apperrors.GitConnectionUnavailable()
	}
	return row.InstallationId.Int64, nil
}

func (s *Service) ListConnectionRepositories(ctx context.Context, org, id uuid.UUID) (models.ConnectionRepositories, error) {
	installation, err := s.connectionInstallation(ctx, s.queries(), org, id)
	if err != nil {
		return models.ConnectionRepositories{}, err
	}
	token, err := s.github.apiToken(ctx, s, installation)
	if err != nil {
		return models.ConnectionRepositories{}, githubFailure(err, apperrors.GitConnectionUnavailable())
	}
	repos, truncated, err := s.github.api.installationRepositories(ctx, token)
	if err != nil {
		return models.ConnectionRepositories{}, githubFailure(err, apperrors.GitConnectionUnavailable())
	}
	out := make([]models.ConnectionRepository, 0, len(repos))
	for _, r := range repos {
		out = append(out, models.ConnectionRepository{
			ExternalID: strconv.FormatInt(r.ID, 10), FullName: r.FullName, DefaultBranch: r.DefaultBranch, Private: r.Private,
		})
	}
	return models.ConnectionRepositories{Items: out, Truncated: truncated}, nil
}
