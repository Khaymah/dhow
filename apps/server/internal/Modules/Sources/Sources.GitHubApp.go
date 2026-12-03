package sources

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	ratelimit "github.com/Khaymah/dhow/apps/server/internal/Core/RateLimit"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
	"github.com/Khaymah/dhow/internal/netguard"
)

const (
	limitGitHubStart   = "github-setup-start"
	flowManifest       = "manifest"
	flowInstall        = "install"
	contextAppKey      = "github-app-private-key:"
	contextAppWebhook  = "github-app-webhook-secret:" //nolint:gosec // An encryption context label, not a credential.
	contextAppClient   = "github-app-client-secret:"
	targetSettings     = "settings"
	groupGitHub        = "github"
	defaultAppName     = "Dhow"
	fieldOrganization  = "Organization"
	fieldName          = "Name"
	maxAppNameLen      = 34
	manifestSecretKind = "manifest"
)

var organizationPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

type GitHubOptions struct {
	APIURL string
	WebURL string
	TLS    *tls.Config
}

type cachedToken struct {
	value string
	until time.Time
}

type githubState struct {
	api            *githubAPI
	privateKeys    *keys.Column
	webhookSecrets *keys.Column
	clientSecrets  *keys.Column
	mu             sync.Mutex
	tokens         map[int64]cachedToken
}

func newGitHubState(o Options, values *keys.Values, now func() time.Time) (*githubState, error) {
	privateKeys, err := values.Column(GitHubPrivateKeySpec())
	if err != nil {
		return nil, err
	}
	webhookSecrets, err := values.Column(GitHubWebhookSecretSpec())
	if err != nil {
		return nil, err
	}
	clientSecrets, err := values.Column(GitHubClientSecretSpec())
	if err != nil {
		return nil, err
	}
	api, web := o.GitHub.APIURL, o.GitHub.WebURL
	if api == "" {
		api = config.GitHubAPIURL
	}
	if web == "" {
		web = config.GitHubWebURL
	}
	client := o.Dialer.HTTPClient(netguard.ClientOptions{TLS: o.GitHub.TLS})
	return &githubState{
		api:         &githubAPI{api: api, web: web, client: client, now: now},
		privateKeys: privateKeys, webhookSecrets: webhookSecrets, clientSecrets: clientSecrets, tokens: map[int64]cachedToken{},
	}, nil
}

func (g *githubState) forget() {
	g.mu.Lock()
	defer g.mu.Unlock()
	clear(g.tokens)
}

func githubContext(kind string, id uuid.UUID) []byte { return []byte(kind + id.String()) }

func (s *Service) GitHubWebhookURL() string {
	return s.publicURL + config.WebhookPrefix + config.GitHubWebhookPath
}

func (s *Service) activeGitHubApp(ctx context.Context, q *sqlc.Queries) (sqlc.GitHubApp, error) {
	row, err := q.GitHubAppActive(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GitHubApp{}, apperrors.GitHubAppNotConfigured()
	}
	return row, err
}

func (s *Service) gitHubAppOf(row sqlc.GitHubApp) models.GitHubApp {
	return models.GitHubApp{
		Configured: true, AppID: row.AppId, Slug: row.Slug, WebhookURL: s.GitHubWebhookURL(), CreatedAt: row.CreatedAt,
		InstallURL: s.github.api.web + "/apps/" + url.PathEscape(row.Slug) + "/installations/new",
	}
}

func (s *Service) GitHubApp(ctx context.Context) (models.GitHubApp, error) {
	row, err := s.queries().GitHubAppActive(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.GitHubApp{WebhookURL: s.GitHubWebhookURL()}, nil
	}
	if err != nil {
		return models.GitHubApp{}, err
	}
	return s.gitHubAppOf(row), nil
}

func newState() (string, []byte, error) {
	raw, err := randomBytes(config.GitHubStateBytes)
	if err != nil {
		return "", nil, err
	}
	state := base64.RawURLEncoding.EncodeToString(raw)
	return state, stateHash(state), nil
}

func stateHash(state string) []byte {
	sum := sha256.Sum256([]byte(state))
	return sum[:]
}

func (s *Service) chargeStart(ctx context.Context, user uuid.UUID) error {
	if s.limiter == nil {
		return nil
	}
	d, err := s.limiter.Take(ctx, ratelimit.Limit{Name: limitGitHubStart, Max: config.GitHubStartPerUser, Window: config.GitHubStartWindow}, user.String())
	if err != nil {
		return err
	}
	return d.Err()
}

func (s *Service) startFlow(ctx context.Context, q *sqlc.Queries, kind string, user uuid.UUID, org *uuid.UUID) (string, time.Time, error) {
	if err := s.chargeStart(ctx, user); err != nil {
		return "", time.Time{}, err
	}
	state, hash, err := newState()
	if err != nil {
		return "", time.Time{}, err
	}
	now := s.now()
	expires := now.Add(config.GitHubFlowTTL)
	err = q.GitHubSetupFlowInsert(ctx, sqlc.GitHubSetupFlowInsertParams{
		Kind: kind, StateHash: hash, UserID: user, OrganizationID: org, ExpiresAt: expires, Now: now,
	})
	return state, expires, err
}

func (s *Service) consumeFlow(ctx context.Context, q *sqlc.Queries, kind, state string, user uuid.UUID, org *uuid.UUID) error {
	_, err := q.GitHubSetupFlowConsume(ctx, sqlc.GitHubSetupFlowConsumeParams{
		StateHash: stateHash(state), Kind: kind, UserID: user, OrganizationID: org, Now: s.now(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.GitHubSetupInvalid()
	}
	return err
}

func (s *Service) manifestFor(name string) (string, error) {
	doc := map[string]any{
		"name": name, "url": s.publicURL,
		"hook_attributes":          map[string]any{"url": s.GitHubWebhookURL(), "active": true},
		"redirect_url":             s.publicURL + config.GitHubManifestBackPath,
		"callback_urls":            []string{s.publicURL + config.GitHubCallbackPath},
		"public":                   false,
		"default_permissions":      map[string]string{"contents": "read", "metadata": "read", "checks": "write", "pull_requests": "read", "members": "read"},
		"default_events":           []string{"push", "pull_request", "check_run"},
		"request_oauth_on_install": true,
	}
	raw, err := json.Marshal(doc)
	return string(raw), err
}

func (s *Service) StartGitHubManifest(ctx context.Context, in models.ManifestInput) (models.GitHubManifest, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.GitHubManifest{}, err
	}
	if in.Name == "" {
		in.Name = defaultAppName
	}
	if len(in.Name) > maxAppNameLen {
		return models.GitHubManifest{}, invalid(fieldName)
	}
	if in.Organization != "" && !organizationPattern.MatchString(in.Organization) {
		return models.GitHubManifest{}, invalid(fieldOrganization)
	}
	if s.publicURL == "" {
		return models.GitHubManifest{}, apperrors.BadRequest()
	}
	if _, err := s.queries().GitHubAppActive(ctx); err == nil {
		return models.GitHubManifest{}, apperrors.GitHubAppExists()
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return models.GitHubManifest{}, err
	}
	manifest, err := s.manifestFor(in.Name)
	if err != nil {
		return models.GitHubManifest{}, err
	}
	state, expires, err := s.startFlow(ctx, s.queries(), flowManifest, p.UserID, nil)
	if err != nil {
		return models.GitHubManifest{}, err
	}
	target := s.github.api.web + "/settings/apps/new"
	if in.Organization != "" {
		target = s.github.api.web + "/organizations/" + url.PathEscape(in.Organization) + "/settings/apps/new"
	}
	return models.GitHubManifest{PostURL: target + "?state=" + url.QueryEscape(state), Manifest: manifest, ExpiresAt: expires}, nil
}

func (s *Service) FinishGitHubManifest(ctx context.Context, code, state string) (models.GitHubApp, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.GitHubApp{}, err
	}
	if err := s.consumeFlow(ctx, s.queries(), flowManifest, state, p.UserID, nil); err != nil {
		return models.GitHubApp{}, err
	}
	if _, err := s.queries().GitHubAppActive(ctx); err == nil {
		return models.GitHubApp{}, apperrors.GitHubAppExists()
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return models.GitHubApp{}, err
	}
	made, err := s.github.api.convertManifest(ctx, code)
	if err != nil {
		return models.GitHubApp{}, githubFailure(err, apperrors.GitHubSetupInvalid())
	}
	pem := []byte(made.PEM)
	defer clear(pem)
	if _, err := ParsePrivateKey(pem); err != nil {
		return models.GitHubApp{}, apperrors.GitHubRequestFailed(err)
	}
	row, err := s.saveGitHubApp(ctx, p.UserID, made)
	if err != nil {
		return models.GitHubApp{}, err
	}
	if err := s.auditInstance(ctx, p.UserID, "app_created"); err != nil {
		return models.GitHubApp{}, err
	}
	return s.gitHubAppOf(row), nil
}

func (s *Service) saveGitHubApp(ctx context.Context, actor uuid.UUID, made ghManifestApp) (sqlc.GitHubApp, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return sqlc.GitHubApp{}, err
	}
	var row sqlc.GitHubApp
	err = dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		owner := keys.InstanceOwner()
		pem := []byte(made.PEM)
		defer clear(pem)
		sealedKey, err := s.github.privateKeys.SealIn(ctx, q, owner, githubContext(contextAppKey, id), pem)
		if err != nil {
			return err
		}
		sealedHook, err := s.github.webhookSecrets.SealIn(ctx, q, owner, githubContext(contextAppWebhook, id), []byte(made.WebhookSecret))
		if err != nil {
			return err
		}
		sealedClient, err := s.github.clientSecrets.SealIn(ctx, q, owner, githubContext(contextAppClient, id), []byte(made.ClientSecret))
		if err != nil {
			return err
		}
		row, err = q.GitHubAppInsert(ctx, sqlc.GitHubAppInsertParams{
			ID: id, AppID: made.ID, Slug: made.Slug, ClientID: made.ClientID, PrivateKeySealed: sealedKey, WebhookSecretSealed: sealedHook,
			ClientSecretSealed: sealedClient, CreatedByUserID: actor, Now: s.now(),
		})
		return err
	})
	if err != nil && isUniqueViolation(err) {
		return sqlc.GitHubApp{}, apperrors.GitHubAppExists()
	}
	return row, err
}

func (s *Service) RemoveGitHubApp(ctx context.Context) (models.GitHubApp, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.GitHubApp{}, err
	}
	var closed []sqlc.GitHubRevokeAllConnectionsRow
	err = dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		app, err := q.GitHubAppLockActive(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.GitHubAppNotConfigured()
		}
		if err != nil {
			return err
		}
		if _, err = q.GitHubAppRemove(ctx, sqlc.GitHubAppRemoveParams{ID: app.Id, Now: s.now()}); err != nil {
			return err
		}
		closed, err = q.GitHubRevokeAllConnections(ctx, s.now())
		return err
	})
	if err != nil {
		return models.GitHubApp{}, err
	}
	s.github.forget()
	for _, c := range closed {
		if err := s.auditConnection(ctx, eventbus.ProjectGitConnectionClosed, &p.UserID, c.OrganizationId, c.Id, map[string]string{"Reason": "app_removed"}); err != nil {
			return models.GitHubApp{}, err
		}
	}
	if err := s.auditInstance(ctx, p.UserID, "app_removed"); err != nil {
		return models.GitHubApp{}, err
	}
	return models.GitHubApp{WebhookURL: s.GitHubWebhookURL()}, nil
}

func (s *Service) auditInstance(ctx context.Context, actor uuid.UUID, change string) error {
	return s.bus.Publish(ctx, eventbus.Event{Name: eventbus.SystemSettingsChanged, Payload: eventbus.Audited{
		ActorUserID: &actor, TargetType: targetSettings, TargetID: groupGitHub, IP: requestIP(ctx),
		Data: map[string]string{"Group": groupGitHub, "Fields": change},
	}})
}

func (s *Service) openGitHubKey(ctx context.Context, row sqlc.GitHubApp) (*rsa.PrivateKey, error) {
	pem, err := s.github.privateKeys.Open(ctx, keys.InstanceOwner(), githubContext(contextAppKey, row.Id), row.PrivateKeySealed)
	if err != nil {
		return nil, err
	}
	defer clear(pem)
	return ParsePrivateKey(pem)
}

func (s *Service) openGitHubWebhookSecret(ctx context.Context, row sqlc.GitHubApp) ([]byte, error) {
	return s.github.webhookSecrets.Open(ctx, keys.InstanceOwner(), githubContext(contextAppWebhook, row.Id), row.WebhookSecretSealed)
}

func (s *Service) openGitHubClientSecret(ctx context.Context, row sqlc.GitHubApp) ([]byte, error) {
	return s.github.clientSecrets.Open(ctx, keys.InstanceOwner(), githubContext(contextAppClient, row.Id), row.ClientSecretSealed)
}
