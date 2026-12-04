package updates

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	i18n "github.com/Khaymah/dhow/apps/server/internal/Core/I18n"
	outbox "github.com/Khaymah/dhow/apps/server/internal/Core/Outbox"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	keyMailSubject = "mail.update.security.subject"
	keyMailBody    = "mail.update.security.body"
	keyFailSubject = "mail.update.failed.subject"
	keyFailBody    = "mail.update.failed.body"
	updatesPath    = updatesPathBase
	eventMailName  = "system.updates.security_mail"
	eventFailMail  = "system.updates.failed_mail"
)

var mailNamespace = uuid.NewSHA1(uuid.NameSpaceURL, []byte("dhow/update-security-mail"))

type mailBody struct {
	Subject string `json:"Subject"`
	Body    string `json:"Body"`
}

func notesFor(locale i18n.Locale, rel updatefeed.Release) string {
	if locale == i18n.En {
		return rel.Notes.En
	}
	return rel.Notes.Ar
}

func (s *Service) message(locale i18n.Locale, name string, rel updatefeed.Release) mailBody {
	advisories := strings.Join(rel.Security.Advisories, ", ")
	replacer := strings.NewReplacer(
		"{name}", oneLine(name), "{version}", rel.Version, "{severity}", rel.Security.Severity, "{advisories}", advisories,
		"{notes}", notesFor(locale, rel), "{current}", s.version, "{link}", s.publicURL+updatesPath,
	)
	return mailBody{
		Subject: oneLine(replacer.Replace(i18n.Translate(locale, keyMailSubject))),
		Body:    replacer.Replace(i18n.Translate(locale, keyMailBody)),
	}
}

func oneLine(v string) string {
	return strings.Join(strings.Fields(v), " ")
}

func (s *Service) mailOwners(ctx context.Context, q *sqlc.Queries, rel updatefeed.Release) {
	if !s.mailer.Enabled() {
		return
	}
	owners, err := q.ListUpdateRecipients(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "the security update mail was not queued: owners could not be read", "error", err)
		return
	}
	queued := len(owners) > 0
	for _, o := range owners {
		raw, err := json.Marshal(s.message(i18n.Locale(o.Locale), o.Name, rel))
		if err != nil {
			queued = false
			continue
		}
		entry := outbox.Entry{
			Kind: outbox.KindInternalEmail, RecipientUserID: &o.Id, EventID: uuid.NewSHA1(mailNamespace, []byte(rel.Version+o.Id.String())),
			EventName: eventMailName, Payload: raw, NextAttemptAt: s.now(),
		}
		if _, err := outbox.Enqueue(ctx, q, entry); err != nil {
			s.log.WarnContext(ctx, "the security update mail was not queued", "user_id", o.Id.String(), "error", err)
			queued = false
		}
	}
	if !queued {
		return
	}
	if err := q.MarkUpdateVersionNotified(ctx, rel.Version); err != nil {
		s.log.WarnContext(ctx, "the security update mail was queued but not marked", "error", err)
	}
}

func (s *Service) failureMessage(locale i18n.Locale, name string, st HelperStatus) mailBody {
	replacer := strings.NewReplacer(
		"{name}", oneLine(name), "{from}", st.From, "{to}", st.To, "{reason}", st.Code, "{link}", s.publicURL+updatesPath,
	)
	return mailBody{
		Subject: oneLine(replacer.Replace(i18n.Translate(locale, keyFailSubject))),
		Body:    replacer.Replace(i18n.Translate(locale, keyFailBody)),
	}
}

func (s *Service) mailHelperFailure(ctx context.Context, q *sqlc.Queries, st HelperStatus) {
	if !s.mailer.Enabled() {
		return
	}
	owners, err := q.ListUpdateRecipients(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "the update failure mail was not queued: owners could not be read", "error", err)
		return
	}
	for _, o := range owners {
		raw, err := json.Marshal(s.failureMessage(i18n.Locale(o.Locale), o.Name, st))
		if err != nil {
			continue
		}
		entry := outbox.Entry{
			Kind: outbox.KindInternalEmail, RecipientUserID: &o.Id, EventID: uuid.NewSHA1(mailNamespace, []byte(st.RequestId+o.Id.String())),
			EventName: eventFailMail, Payload: raw, NextAttemptAt: s.now(),
		}
		if _, err := outbox.Enqueue(ctx, q, entry); err != nil {
			s.log.WarnContext(ctx, "the update failure mail was not queued", "user_id", o.Id.String(), "error", err)
		}
	}
}
