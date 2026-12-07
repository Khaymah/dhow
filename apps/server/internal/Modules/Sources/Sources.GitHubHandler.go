package sources

import (
	"net/http"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	middleware "github.com/Khaymah/dhow/apps/server/internal/Core/Middleware"
	ratelimit "github.com/Khaymah/dhow/apps/server/internal/Core/RateLimit"
	response "github.com/Khaymah/dhow/apps/server/internal/Core/Response"
)

const limitGitHubFailures = "webhook-github-fail"

func (h *webhookHandler) github(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	network := ratelimit.Network(middleware.ClientIPFrom(ctx))
	if ae := h.take(ctx, limitPerIP, config.WebhookPerIPMax, network); ae != nil {
		h.fail(w, r, ae)
		return
	}
	hook, err := h.service.OpenGitHubHook(ctx)
	if err != nil {
		h.fail(w, r, apperrors.From(err))
		return
	}
	body, ae := h.read(w, r, hook.Known())
	if ae != nil {
		h.fail(w, r, ae)
		return
	}
	res, err := h.service.ReceiveGitHubFor(ctx, hook, r.Header, body)
	if err != nil {
		ae := apperrors.From(err)
		if hook.Known() && ae.Code == apperrors.CodeWebhookRejected {
			if limited := h.take(ctx, limitGitHubFailures, config.WebhookFailuresPerHook, "github"); limited != nil {
				ae = limited
			}
		}
		h.fail(w, r, ae)
		return
	}
	if res.Duplicate {
		response.Success(w, http.StatusOK, nil, messageWebhookDuplicate, nil)
		return
	}
	response.Success(w, http.StatusAccepted, nil, messageWebhookAccepted, nil)
}
