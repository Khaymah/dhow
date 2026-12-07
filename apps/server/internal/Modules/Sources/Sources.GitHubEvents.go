package sources

import (
	"context"
	"errors"
	"strconv"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	triggers "github.com/Khaymah/dhow/apps/server/internal/Core/Triggers"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
	"github.com/Khaymah/dhow/internal/gitref"
)

type githubPush struct {
	Ref        string `json:"Ref"`
	After      string `json:"After"`
	Deleted    bool   `json:"Deleted"`
	HeadCommit *struct {
		ID string `json:"Id"`
	} `json:"Head_commit"`
	Sender struct {
		Login string `json:"Login"`
	} `json:"Sender"`
}

type githubPullEvent struct {
	Number      int `json:"Number"`
	PullRequest struct {
		Head struct {
			Sha string `json:"Sha"`
		} `json:"Head"`
	} `json:"Pull_request"`
}

type githubDecision struct {
	trigger triggers.Trigger
	event   string
	ref     string
	sha     string
	actor   string
	reason  string
}

func ignoredBecause(event, reason string) githubDecision {
	return githubDecision{event: event, reason: reason}
}

func (s *Service) githubRepositoryEvent(ctx context.Context, in githubIncoming, env githubEnvelope, body []byte) (models.Received, error) {
	if env.Installation.ID <= 0 || env.Repository.ID <= 0 {
		return models.Received{Outcome: models.OutcomeIgnored, Reason: models.ReasonNotLinked}, nil
	}
	linked, err := s.queries().GitHubRepositoriesByExternal(ctx, sqlc.GitHubRepositoriesByExternalParams{
		InstallationID: int8Of(env.Installation.ID), ExternalID: text(externalID(env.Repository.ID)),
	})
	if err != nil {
		return models.Received{}, err
	}
	var open []sqlc.Repository
	duplicates := 0
	for _, l := range linked {
		seen, err := s.githubSeen(ctx, l.Repository, in)
		if err != nil {
			return models.Received{}, err
		}
		if seen {
			duplicates++
			continue
		}
		open = append(open, l.Repository)
	}
	switch {
	case len(linked) == 0:
		return models.Received{Outcome: models.OutcomeIgnored, Reason: models.ReasonNotLinked}, nil
	case len(open) == 0:
		return models.Received{Duplicate: true}, nil
	}
	access, err := s.githubAccessOf(ctx, open[0].OrganizationId, open[0].Id)
	if err != nil {
		return models.Received{}, err
	}
	decision, err := s.decideGitHub(ctx, in.event, access, env, body)
	if errors.Is(err, ErrRepositoryNotInInstallation) {
		decision, err = ignoredBecause(in.event, models.ReasonNotLinked), nil
	}
	if err != nil {
		return models.Received{}, err
	}
	var last models.Received
	for _, repo := range open {
		got, err := s.recordGitHub(ctx, repo, in, decision)
		if err != nil {
			return models.Received{}, err
		}
		if !got.Duplicate {
			last = got
		}
	}
	return last, nil
}

func (s *Service) githubSeen(ctx context.Context, repo sqlc.Repository, in githubIncoming) (bool, error) {
	return s.githubSeenIn(ctx, s.queries(), githubHookID(repo.Id), in)
}

func (s *Service) decideGitHub(ctx context.Context, event string, a githubAccess, env githubEnvelope, body []byte) (githubDecision, error) {
	switch event {
	case eventPush:
		return s.decidePush(ctx, a, body)
	case eventPullRequest:
		return s.decidePull(ctx, a, env, body)
	default:
		if env.Action == "rerequested" {
			return ignoredBecause(eventCheckRun, models.ReasonRerunUnsupported), nil
		}
		return ignoredBecause(eventCheckRun, models.ReasonEventNotSupported), nil
	}
}

func (s *Service) decidePush(ctx context.Context, a githubAccess, body []byte) (githubDecision, error) {
	var p githubPush
	if err := decodeLoose(body, &p); err != nil {
		return githubDecision{}, err
	}
	ref, err := gitref.Parse(p.Ref)
	if err != nil || (ref.Kind != gitref.KindBranch && ref.Kind != gitref.KindTag) || !gitref.ValidSha(p.After) {
		return ignoredBecause(eventPush, models.ReasonEventNotSupported), nil
	}
	event, name := triggers.EventPush, eventPush
	if ref.Kind == gitref.KindTag {
		event, name = triggers.EventTag, "tag"
	}
	if p.Deleted || gitref.IsZeroSha(p.After) {
		return ignoredBecause(name, models.ReasonRefDeleted), nil
	}
	head, err := s.github.headOfRef(ctx, s, a, p.Ref)
	if errors.Is(err, ErrGitHubNotFound) {
		return ignoredBecause(name, models.ReasonRefDeleted), nil
	}
	if err != nil {
		return githubDecision{}, err
	}
	announced := head == p.After || (p.HeadCommit != nil && head == p.HeadCommit.ID)
	d := githubDecision{event: name, ref: p.Ref, sha: head, actor: CleanActor(p.Sender.Login)}
	if !announced {
		d.reason = models.ReasonSuperseded
		return d, nil
	}
	d.trigger = triggers.Trigger{Provider: models.ProviderGitHub, Event: event, Ref: p.Ref, Sha: head, Actor: d.actor}
	return d, nil
}

func (s *Service) decidePull(ctx context.Context, a githubAccess, env githubEnvelope, body []byte) (githubDecision, error) {
	if env.Action != "opened" && env.Action != "reopened" && env.Action != "synchronize" {
		return ignoredBecause(eventPullRequest, models.ReasonEventNotSupported), nil
	}
	var p githubPullEvent
	if err := decodeLoose(body, &p); err != nil || p.Number <= 0 {
		return ignoredBecause(eventPullRequest, models.ReasonEventNotSupported), nil
	}
	var pr ghPull
	grant, err := s.grantFor(ctx, a, permReadRefs)
	if err == nil {
		pr, err = s.github.api.pull(ctx, grant.token, grant.repo.FullName, p.Number)
	}
	if errors.Is(err, ErrGitHubNotFound) {
		return ignoredBecause(eventPullRequest, models.ReasonPullNotRunnable), nil
	}
	if err != nil {
		return githubDecision{}, err
	}
	ref := "refs/pull/" + strconv.Itoa(p.Number) + "/head"
	d := githubDecision{event: eventPullRequest, ref: ref, sha: pr.Head.Sha, actor: CleanActor(env.Sender.Login)}
	baseRef := gitref.PrefixBranch + pr.Base.Ref
	switch {
	case pr.State != "open" || gitref.CheckName(pr.Base.Ref) != nil:
		d.reason = models.ReasonPullNotRunnable
	case pr.Head.Sha != p.PullRequest.Head.Sha:
		d.reason = models.ReasonSuperseded
	}
	origin := triggers.PullOriginFork
	if pr.Head.Repo != nil && pr.Head.Repo.ID == pr.Base.Repo.ID {
		origin = triggers.PullOriginSameRepository
	}
	d.trigger = triggers.Trigger{
		Provider: models.ProviderGitHub, Event: triggers.EventPullRequest, Ref: ref, Sha: pr.Head.Sha, BaseRef: baseRef, BaseSha: pr.Base.Sha,
		PrNumber: p.Number, Origin: origin, Actor: d.actor,
	}
	return d, nil
}

func (s *Service) recordGitHub(ctx context.Context, repo sqlc.Repository, in githubIncoming, d githubDecision) (models.Received, error) {
	var out models.Received
	err := dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		var err error
		out, err = s.recordGitHubIn(ctx, q, repo, in, d)
		return err
	})
	return out, err
}

func (s *Service) recordGitHubIn(
	ctx context.Context, q *sqlc.Queries, repo sqlc.Repository, in githubIncoming, d githubDecision,
) (models.Received, error) {
	hookID := githubHookID(repo.Id)
	if err := q.LockWebhookHook(ctx, sqlc.LockWebhookHookParams{Provider: models.ProviderGitHub, HookID: hookID}); err != nil {
		return models.Received{}, err
	}
	seen, err := s.githubSeenIn(ctx, q, hookID, in)
	if err != nil || seen {
		return models.Received{Duplicate: seen}, err
	}
	locked, err := q.LockRepositoryByProject(ctx, sqlc.LockRepositoryByProjectParams{ProjectID: repo.ProjectId, OrganizationID: repo.OrganizationId})
	if err != nil {
		return models.Received{}, err
	}
	reason, err := s.outcome(ctx, q, locked, models.Event{Ignore: d.reason})
	if err != nil {
		return models.Received{}, err
	}
	out := models.Received{Outcome: models.OutcomeTriggered, Reason: reason}
	if reason != "" {
		out.Outcome = models.OutcomeIgnored
	}
	row, err := q.InsertWebhookDelivery(ctx, sqlc.InsertWebhookDeliveryParams{
		Provider: models.ProviderGitHub, HookID: hookID, DeliveryID: in.delivery, PayloadDigest: in.digest, OrganizationID: &repo.OrganizationId,
		RepositoryID: &repo.Id, Event: d.event, Ref: text(d.ref), Sha: text(d.sha), Outcome: out.Outcome, Reason: text(reason), Now: in.now,
	})
	if err != nil {
		return models.Received{}, err
	}
	out.DeliveryID = row.Id
	if err := q.TouchRepositoryDelivery(ctx, sqlc.TouchRepositoryDeliveryParams{ID: repo.Id, Now: in.now}); err != nil {
		return models.Received{}, err
	}
	if out.Outcome != models.OutcomeTriggered || s.triggers == nil {
		return out, nil
	}
	t := d.trigger
	t.OrganizationID, t.ProjectID, t.RepositoryID, t.DeliveryID = repo.OrganizationId, repo.ProjectId, repo.Id, row.Id
	_, err = s.triggers.Deliver(ctx, q, t)
	return out, err
}

func (s *Service) githubSeenIn(ctx context.Context, q *sqlc.Queries, hookID string, in githubIncoming) (bool, error) {
	return q.WebhookDeliverySeen(ctx, sqlc.WebhookDeliverySeenParams{
		Provider: models.ProviderGitHub, HookID: hookID, DeliveryID: in.delivery, DeliverySince: in.now.Add(-config.WebhookDedupeWindow),
		PayloadDigest: in.digest, DigestSince: in.now.Add(-config.WebhookDigestWindow),
	})
}
