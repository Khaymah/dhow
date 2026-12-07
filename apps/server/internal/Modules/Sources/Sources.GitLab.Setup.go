package sources

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
	"github.com/Khaymah/dhow/internal/gitref"
	"github.com/Khaymah/dhow/internal/gitsource"
	"github.com/Khaymah/dhow/internal/logging"
)

type gitlabLink struct {
	org, project, actor uuid.UUID
	base                gitlabBase
	fullName            string
	externalID          string
	branch              string
	url                 gitsource.URL
	hostKey             string
	mode                string
	hookID              string
	hookSecret          string
	deployPublic        string
	deployPrivate       []byte
	apiToken            string
	apiExpires          *time.Time
	now                 time.Time
}

func (l *gitlabLink) wipe() {
	clear(l.deployPrivate)
}

func (s *Service) prepareLink(l *gitlabLink) error {
	var err error
	if l.hookID, err = newHookID(); err != nil {
		return err
	}
	if l.hookSecret, err = newWebhookSecret(); err != nil {
		return err
	}
	l.deployPublic, l.deployPrivate, err = generateDeployKey()
	return err
}

func (s *Service) pinHostKey(ctx context.Context, l *gitlabLink) error {
	if err := s.chargeDial(ctx, l.org, l.actor); err != nil {
		return err
	}
	key, err := s.fetchHostKey(ctx, l.url)
	if err != nil {
		return err
	}
	l.hostKey = authorizedLine(key)
	return nil
}

func (s *Service) insertGitLab(ctx context.Context, q *sqlc.Queries, l *gitlabLink) (sqlc.Repository, error) {
	if err := s.freeProject(ctx, q, l.org, l.project); err != nil {
		return sqlc.Repository{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return sqlc.Repository{}, err
	}
	conn, err := q.UpsertGitLabConnection(ctx, sqlc.UpsertGitLabConnectionParams{
		OrganizationID: l.org, BaseUrl: text(l.base.URL), CreatedByUserID: l.actor, Now: l.now,
	})
	if err != nil {
		return sqlc.Repository{}, err
	}
	owner := keys.ProjectOwner(l.project)
	deploy, err := s.deployKeys.SealIn(ctx, q, owner, sealContext(contextDeploy, id), l.deployPrivate)
	if err != nil {
		return sqlc.Repository{}, err
	}
	secret, err := s.sealWebhookSecret(ctx, q, l.project, id, l.hookSecret)
	if err != nil {
		return sqlc.Repository{}, err
	}
	params := sqlc.InsertGitLabRepositoryParams{
		ID: id, OrganizationID: l.org, ProjectID: l.project, ConnectionID: &conn, ExternalID: text(l.externalID), FullName: l.fullName,
		CloneUrl: l.url.String(), DefaultBranch: l.branch, PendingHostKey: text(l.hostKey), Now: l.now, DeployKeyPublic: text(l.deployPublic),
		DeployKeySealed: deploy, WebhookSecretSealed: secret, HookID: text(l.hookID), SetupMode: text(l.mode), CreatedByUserID: l.actor,
	}
	if l.apiToken != "" {
		params.ApiTokenSealed, err = s.apiTokens.SealIn(ctx, q, owner, sealContext(contextGitLabAPI, id), []byte(l.apiToken))
		if err != nil {
			return sqlc.Repository{}, err
		}
		params.ApiTokenExpiresAt = l.apiExpires
	}
	return q.InsertGitLabRepository(ctx, params)
}

func (s *Service) storeLink(ctx context.Context, p auth.Principal, l *gitlabLink) (models.Repository, error) {
	repo, err := s.commitLink(ctx, l)
	if err != nil {
		return models.Repository{}, err
	}
	return repo, s.auditLink(ctx, p, l, repo)
}

func (s *Service) commitLink(ctx context.Context, l *gitlabLink) (models.Repository, error) {
	var row sqlc.Repository
	err := dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		var err error
		row, err = s.insertGitLab(ctx, q, l)
		return err
	})
	if err != nil {
		return models.Repository{}, err
	}
	return s.repositoryOf(row), nil
}

func (s *Service) auditLink(ctx context.Context, p auth.Principal, l *gitlabLink, repo models.Repository) error {
	data := map[string]string{
		"Provider": models.ProviderGitLab, "Host": l.url.Host, "Transport": string(l.url.Transport), "DefaultBranch": l.branch, "SetupMode": l.mode,
	}
	if fp := repo.PendingHostKeyFingerprint; fp != "" {
		data["Fingerprint"] = fp
	}
	return s.audit(ctx, p, eventbus.ProjectRepositoryLinked, repo, data)
}

func branchOf(proj gitlabProject) string {
	if proj.DefaultBranch != "" && gitref.CheckName(proj.DefaultBranch) == nil {
		return proj.DefaultBranch
	}
	return models.DefaultBranch
}

func (s *Service) CompleteGitLab(ctx context.Context, org, project uuid.UUID, in models.GitLabCallback) (models.Repository, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.Repository{}, err
	}
	flow, err := s.takeFlow(ctx, p, org, project, in.State)
	if err != nil {
		return models.Repository{}, err
	}
	app, err := s.gitlabApplication(ctx, flow.BaseUrl.String)
	if err != nil {
		return models.Repository{}, err
	}
	defer clear(app.secret)
	base, ae := normalizeBase(flow.BaseUrl.String)
	if ae != nil {
		return models.Repository{}, ae
	}
	sess := gitlabSession{base: base, app: app}
	defer func() { s.revokeToken(ctx, sess) }()
	if err := s.exchangeCode(ctx, &sess, in.State, in.Code); err != nil {
		return models.Repository{}, err
	}
	if err := s.vetToken(ctx, sess); err != nil {
		return models.Repository{}, err
	}
	proj, err := s.lookupProject(ctx, sess, flow.RemoteProject.String)
	if err != nil {
		return models.Repository{}, err
	}
	u, err := gitsource.Parse(proj.SSHURL)
	if err != nil {
		return models.Repository{}, apperrors.GitLabUnavailable(err)
	}
	if u.Transport != gitsource.TransportSSH || !strings.EqualFold(u.Host, sess.base.Host) {
		return models.Repository{}, invalid(fieldCloneURL)
	}
	l := &gitlabLink{
		org: org, project: project, actor: p.UserID, base: sess.base, fullName: proj.PathWithNamespace,
		externalID: strconv.Itoa(proj.ID), branch: branchOf(proj), url: u, mode: models.SetupOAuth, now: s.now(),
	}
	defer l.wipe()
	if err := s.freeProject(ctx, s.queries(), org, project); err != nil {
		return models.Repository{}, err
	}
	if err := s.pinHostKey(ctx, l); err != nil {
		return models.Repository{}, err
	}
	if err := s.prepareLink(l); err != nil {
		return models.Repository{}, err
	}
	undo, err := s.provisionGitLab(ctx, sess, l)
	if err != nil {
		return models.Repository{}, err
	}
	repo, err := s.commitLink(ctx, l)
	if err != nil {
		undo(ctx)
		return models.Repository{}, err
	}
	return repo, s.auditLink(ctx, p, l, repo)
}

func (s *Service) provisionGitLab(ctx context.Context, sess gitlabSession, l *gitlabLink) (func(context.Context), error) {
	base, token, remote := sess.base.URL, sess.token, l.externalID
	keyID, err := s.gitlab.addDeployKey(ctx, base, token, remote, l.deployPublic)
	if err != nil {
		return nil, remoteSetupFailure(err)
	}
	hookID, err := s.gitlab.addHook(ctx, base, token, remote, s.WebhookURLOf(models.ProviderGitLab, l.hookID), l.hookSecret)
	projectToken := ""
	undo := func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
		defer cancel()
		if hookID > 0 {
			s.logUndo(ctx, s.gitlab.removeHook(ctx, base, token, remote, hookID))
		}
		s.logUndo(ctx, s.gitlab.removeDeployKey(ctx, base, token, remote, keyID))
		if projectToken != "" {
			s.logUndo(ctx, s.gitlab.revokeSelf(ctx, base, projectToken))
		}
	}
	if err != nil {
		undo(ctx)
		return nil, remoteSetupFailure(err)
	}
	expires := l.now.Add(config.GitLabTokenLifetime - 24*time.Hour)
	created, err := s.gitlab.createProjectToken(ctx, base, token, remote, expires)
	switch status := statusOf(err); {
	case err == nil && created.Token != "":
		l.apiToken, l.apiExpires, projectToken = created.Token, &expires, created.Token
	case status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden ||
		status == http.StatusNotFound || status == http.StatusUnprocessableEntity || err == nil:
		s.log.WarnContext(ctx, "gitlab gave no project access token; commit statuses and the head check stay off for this repository",
			"status", status)
	default:
		undo(ctx)
		return nil, gitlabFailure(err)
	}
	return undo, nil
}

func (s *Service) logUndo(ctx context.Context, err error) {
	if err != nil {
		s.log.WarnContext(ctx, "a gitlab key, webhook or project token made for a failed connection could not be removed; remove it in GitLab",
			"error", logging.UserValue(err.Error()))
	}
}

func remoteSetupFailure(err error) error {
	if status := statusOf(err); status == http.StatusUnauthorized || status == http.StatusForbidden {
		return apperrors.GitLabProjectAccess()
	}
	return gitlabFailure(err)
}

func (s *Service) manualURL(base gitlabBase, project, cloneURL string) (gitsource.URL, *apperrors.AppError) {
	raw := strings.TrimSpace(cloneURL)
	if raw == "" {
		raw = "ssh://git@" + base.Host + "/" + project + ".git"
	}
	u, err := gitsource.Parse(raw)
	if err != nil || u.Transport != gitsource.TransportSSH || !strings.EqualFold(u.Host, base.Host) {
		return gitsource.URL{}, invalid(fieldCloneURL)
	}
	return u, nil
}

func (s *Service) LinkGitLabManual(ctx context.Context, org, project uuid.UUID, in models.GitLabManualInput) (models.Linked, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.Linked{}, err
	}
	base, ae := normalizeBase(in.BaseURL)
	if ae != nil {
		return models.Linked{}, ae
	}
	remote, ae := checkProject(in.Project)
	if ae != nil || numberPattern.MatchString(remote) {
		return models.Linked{}, invalid(fieldProject)
	}
	u, ae := s.manualURL(base, remote, in.CloneURL)
	if ae != nil {
		return models.Linked{}, ae
	}
	branch := models.DefaultBranch
	if in.DefaultBranch != nil {
		if branch = *in.DefaultBranch; gitref.CheckName(branch) != nil {
			return models.Linked{}, invalid(fieldDefaultBranch)
		}
	}
	l := &gitlabLink{
		org: org, project: project, actor: p.UserID, base: base, fullName: remote, branch: branch, url: u, mode: models.SetupManual, now: s.now(),
	}
	defer l.wipe()
	if err := s.freeProject(ctx, s.queries(), org, project); err != nil {
		return models.Linked{}, err
	}
	if err := s.pinHostKey(ctx, l); err != nil {
		return models.Linked{}, err
	}
	if err := s.prepareLink(l); err != nil {
		return models.Linked{}, err
	}
	repo, err := s.storeLink(ctx, p, l)
	if err != nil {
		return models.Linked{}, err
	}
	return models.Linked{Repository: repo, WebhookSecret: l.hookSecret, Created: true}, nil
}
