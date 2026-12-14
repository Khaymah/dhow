package e2e_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptest "github.com/Khaymah/dhow/apps/server/internal/App/Testing"
	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	notifications "github.com/Khaymah/dhow/apps/server/internal/Modules/Notifications"
)

type signatureResult struct {
	Outcome string
	Status  int
}

func (w *world) signatureTest(c *apptest.Client, channel string) (signatureResult, apptest.Response) {
	w.t.Helper()
	res := c.Do(apptest.Request{Method: http.MethodPost, Path: w.projectPath("/notification-channels/" + channel + "/signature-test")})
	var out signatureResult
	if res.Status == http.StatusOK {
		res.Decode(w.t, &out)
	}
	return out, res
}

func TestASignatureTestSendsOneWrongSignatureMarkedAsATestWithNoEventData(t *testing.T) {
	w := newWorld(t)
	created := w.webhook("ops", hookURL)

	got, res := w.signatureTest(w.owner, created.Channel.Id)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	assert.Equal(t, signatureResult{Outcome: "accepted", Status: http.StatusOK}, got, "a receiver that answers 2xx does not verify the signature")

	sent := w.recv.requests()
	require.Len(t, sent, 1)
	header := sent[0].Header
	assert.Equal(t, notifications.EventSignatureTest, header.Get(notifications.HeaderEvent))
	assert.True(t, len(header.Get(notifications.HeaderSignature)) > len(notifications.SignatureScheme), "the signature has the real shape")
	seconds, err := strconv.ParseInt(header.Get(notifications.HeaderTimestamp), 10, 64)
	require.NoError(t, err)
	assert.False(t, notifications.Verify(created.Secret, header.Get(notifications.HeaderSignature), header.Get(notifications.HeaderTimestamp), sent[0].Body, time.Unix(seconds, 0)),
		"the signature is wrong on purpose")

	var body map[string]any
	require.NoError(t, json.Unmarshal(sent[0].Body, &body))
	assert.Equal(t, notifications.EventSignatureTest, body["Event"])
	assert.Equal(t, notifications.StatusTest, body["Status"])
	assert.ElementsMatch(t, []string{"Event", "EventId", "Time", "Status"}, keysOf(body), "no project, environment, branch or run data")
	assert.Equal(t, 1, w.env.AuditCount("notification.signature_tested"))
	assert.NotContains(t, string(res.Raw), created.Secret)
	assert.NotContains(t, string(res.Raw), "SECRETPATHTOKEN")
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestASignatureTestAnswerIsRejectedWhenTheReceiverRefusesAndUnreachableOtherwise(t *testing.T) {
	w := newWorld(t, http.StatusUnauthorized)
	created := w.webhook("ops", hookURL)

	got, res := w.signatureTest(w.owner, created.Channel.Id)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	assert.Equal(t, signatureResult{Outcome: "rejected", Status: http.StatusUnauthorized}, got)

	w.recv.script(http.StatusInternalServerError)
	got, _ = w.signatureTest(w.owner, created.Channel.Id)
	assert.Equal(t, signatureResult{Outcome: "rejected", Status: http.StatusInternalServerError}, got)

	w.recv.mu.Lock()
	w.recv.location = "https://example.com/elsewhere"
	w.recv.mu.Unlock()
	w.recv.script(http.StatusFound)
	got, _ = w.signatureTest(w.owner, created.Channel.Id)
	assert.Equal(t, signatureResult{Outcome: "unreachable"}, got, "a redirect is never followed")
}

func TestASignatureTestUsesTheSameAddressGuardsAsADelivery(t *testing.T) {
	w := newWorld(t)
	created := w.webhook("ops", hookURL)
	w.dns.set(hookHost, "169.254.169.254")
	dials := w.dials.Load()

	got, res := w.signatureTest(w.owner, created.Channel.Id)
	require.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	assert.Equal(t, signatureResult{Outcome: "unreachable"}, got)
	assert.Equal(t, dials, w.dials.Load(), "an address that must not be reached is not dialed")
	assert.Empty(t, w.recv.requests())
}

func TestASignatureTestIsOnlyForAnEnabledWebhookOfAManager(t *testing.T) {
	w := newWorld(t)
	hook := w.webhook("ops", hookURL)
	mail := w.emailChannel("team", "en")
	developer, _ := w.env.SignedIn(w.org, "dev@example.com", "developer")
	maintainer, _ := w.env.SignedIn(w.org, "maint@example.com", "maintainer")

	_, res := w.signatureTest(w.owner, mail.Channel.Id)
	assert.Equal(t, http.StatusUnprocessableEntity, res.Status, "only a webhook has a signature")
	_, res = w.signatureTest(developer, hook.Channel.Id)
	assert.Equal(t, http.StatusForbidden, res.Status)
	got, res := w.signatureTest(maintainer, hook.Channel.Id)
	assert.Equal(t, http.StatusOK, res.Status, string(res.Raw))
	assert.Equal(t, "accepted", got.Outcome)

	orgHook, created := w.create(w.owner, w.orgPath("/notification-channels"), map[string]any{
		"Kind": "webhook", "Name": "org-hook", "Url": hookURL, "CurrentFactor": w.factor(),
	})
	require.Equal(t, http.StatusCreated, created.Status, string(created.Raw))
	orgPath := w.orgPath("/notification-channels/" + orgHook.Channel.Id + "/signature-test")
	assert.Equal(t, http.StatusForbidden, maintainer.Do(apptest.Request{Method: http.MethodPost, Path: orgPath}).Status, "the organization channels need an Owner or an Admin")
	assert.Equal(t, http.StatusOK, w.owner.Do(apptest.Request{Method: http.MethodPost, Path: orgPath}).Status)

	_, err := w.env.Pool.Exec(t.Context(), `UPDATE "NotificationChannels" SET "Enabled" = false, "DisabledReason" = 'failures' WHERE "Id" = $1`, hook.Channel.Id)
	require.NoError(t, err)
	_, res = w.signatureTest(w.owner, hook.Channel.Id)
	assert.Equal(t, http.StatusConflict, res.Status)
}

func TestASignatureTestIsRateLimited(t *testing.T) {
	w := newWorld(t)
	created := w.webhook("ops", hookURL)
	for i := range config.NotifyTestPerUser {
		_, res := w.signatureTest(w.owner, created.Channel.Id)
		require.Equal(t, http.StatusOK, res.Status, "request %d: %s", i, res.Raw)
	}
	_, res := w.signatureTest(w.owner, created.Channel.Id)
	assert.Equal(t, http.StatusTooManyRequests, res.Status)
	require.NotNil(t, res.Error)
	assert.Equal(t, "TEST_RATE_LIMITED", res.Error.Code)
	assert.Len(t, w.recv.requests(), config.NotifyTestPerUser, "the limited request sent nothing")
}
