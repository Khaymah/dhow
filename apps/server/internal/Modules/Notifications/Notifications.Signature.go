package notifications

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	eventbus "github.com/Khaymah/dhow/apps/server/internal/Core/EventBus"
	outbox "github.com/Khaymah/dhow/apps/server/internal/Core/Outbox"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	dbtx "github.com/Khaymah/dhow/apps/server/internal/Database/Tx"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Notifications/Models"
)

func (s *Service) TestSignature(ctx context.Context, scope models.Scope, id uuid.UUID) (models.SignatureTest, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return models.SignatureTest{}, err
	}
	if p.ViaToken() {
		return models.SignatureTest{}, apperrors.SessionRequired()
	}
	if err := s.takeTest(ctx, scope, p.UserID); err != nil {
		return models.SignatureTest{}, err
	}
	ch, err := s.queries().GetNotificationChannel(ctx, sqlc.GetNotificationChannelParams{ID: id, OrganizationID: scope.OrganizationID, ProjectID: scope.ProjectID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return models.SignatureTest{}, apperrors.NotFound()
	case err != nil:
		return models.SignatureTest{}, err
	case ch.Kind != models.KindWebhook:
		return models.SignatureTest{}, apperrors.ValidationFailed(invalid(fieldKind))
	case !ch.Enabled:
		return models.SignatureTest{}, apperrors.ChannelDisabled()
	}
	result, err := s.sendWrongSignature(ctx, ch)
	if err != nil {
		return models.SignatureTest{}, err
	}
	err = dbtx.Run(ctx, s.db, func(q *sqlc.Queries) error {
		actor := p.UserID
		data := s.channelAudit(ch, scope)
		data["Outcome"] = result.Outcome
		return s.audit(ctx, auditEntry{
			name: eventbus.NotificationSignatureTested, org: scope.OrganizationID, actor: &actor, ip: auth.RequestMetaFrom(ctx).IPString(),
			target: targetTest, targetID: ch.Id, tx: q, data: data,
		})
	})
	if err != nil {
		return models.SignatureTest{}, err
	}
	return result, nil
}

func (s *Service) sendWrongSignature(ctx context.Context, ch sqlc.NotificationChannel) (models.SignatureTest, error) {
	cfg, err := s.openConfig(ctx, ch)
	if err != nil {
		return models.SignatureTest{}, err
	}
	if cfg.Secret, err = NewSecret(); err != nil {
		return models.SignatureTest{}, err
	}
	event := uuid.New()
	raw, err := Payload{Event: EventSignatureTest, EventID: event.String(), Time: s.now().UTC().Format(time.RFC3339), Status: StatusTest}.Encode()
	if err != nil {
		return models.SignatureTest{}, err
	}
	item := outbox.Item{ID: uuid.New(), EventID: event, EventName: EventSignatureTest, Payload: raw}
	req, err := s.signedRequest(ctx, cfg, item)
	if err != nil {
		return models.SignatureTest{Outcome: models.OutcomeUnreachable}, nil
	}
	return signatureOutcome(s.send(ctx, ch.Id.String(), ch.Kind, item, req, cfg.sensitive())), nil
}

func signatureOutcome(res outbox.Result) models.SignatureTest {
	switch {
	case res.OK():
		return models.SignatureTest{Outcome: models.OutcomeAccepted, Status: res.Status}
	case res.Code == CodeHTTPStatus:
		return models.SignatureTest{Outcome: models.OutcomeRejected, Status: res.Status}
	default:
		return models.SignatureTest{Outcome: models.OutcomeUnreachable}
	}
}
