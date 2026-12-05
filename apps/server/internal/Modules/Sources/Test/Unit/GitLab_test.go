package unit_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources/Models"
)

func gitlabRequest(token string, event string, body string) sources.WebhookRequest {
	h := http.Header{}
	if token != "" {
		h.Set(sources.HeaderGitLabToken, token)
	}
	if event != "" {
		h.Set(sources.HeaderGitLabEvent, event)
	}
	return sources.WebhookRequest{Header: h, Body: []byte(body), Secret: secret, Now: now}
}

func TestVerifyGitLabWebhook(t *testing.T) {
	good := string(secret)
	tests := []struct {
		name    string
		mutate  func(r *sources.WebhookRequest)
		wantErr bool
	}{
		{name: "right token", mutate: func(*sources.WebhookRequest) {}},
		{name: "wrong token", mutate: func(r *sources.WebhookRequest) { r.Header.Set(sources.HeaderGitLabToken, string(other)) }, wantErr: true},
		{name: "missing token", mutate: func(r *sources.WebhookRequest) { r.Header.Del(sources.HeaderGitLabToken) }, wantErr: true},
		{name: "empty token", mutate: func(r *sources.WebhookRequest) { r.Header.Set(sources.HeaderGitLabToken, "") }, wantErr: true},
		{name: "duplicate token", mutate: func(r *sources.WebhookRequest) { r.Header.Add(sources.HeaderGitLabToken, good) }, wantErr: true},
		{name: "prefix of the token", mutate: func(r *sources.WebhookRequest) { r.Header.Set(sources.HeaderGitLabToken, good[:10]) }, wantErr: true},
		{name: "token with a suffix", mutate: func(r *sources.WebhookRequest) { r.Header.Set(sources.HeaderGitLabToken, good+"x") }, wantErr: true},
		{name: "empty secret", mutate: func(r *sources.WebhookRequest) { r.Secret = nil }, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := gitlabRequest(good, "Push Hook", "{}")
			tc.mutate(&r)
			proof, err := sources.VerifyGitLabWebhook(r)
			if tc.wantErr {
				assert.ErrorIs(t, err, sources.ErrSignature)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, sources.FormatGitLab, proof.Format)
		})
	}
}

func TestGitLabDeliveryID(t *testing.T) {
	r := gitlabRequest(string(secret), "Push Hook", `{"a":1}`)
	r.Header.Set(sources.HeaderGitLabEventUUID, "b7a1c3e2-1111-4222-8333-944455556666")
	proof, err := sources.VerifyGitLabWebhook(r)
	require.NoError(t, err)
	assert.Equal(t, "b7a1c3e2-1111-4222-8333-944455556666", proof.DeliveryID)

	r.Header.Set(sources.HeaderGitLabEventUUID, "bad id with spaces")
	proof, err = sources.VerifyGitLabWebhook(r)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(proof.DeliveryID, "d-"))
	again, err := sources.VerifyGitLabWebhook(r)
	require.NoError(t, err)
	assert.Equal(t, proof.DeliveryID, again.DeliveryID)

	r.Body = []byte(`{"a":2}`)
	other, err := sources.VerifyGitLabWebhook(r)
	require.NoError(t, err)
	assert.NotEqual(t, proof.DeliveryID, other.DeliveryID)
}

func TestParseGitLabEvent(t *testing.T) {
	zero := strings.Repeat("0", 40)
	tests := []struct {
		name    string
		event   string
		body    string
		want    models.Event
		wantErr bool
	}{
		{
			name: "push", event: "Push Hook",
			body: `{"ref":"refs/heads/main","checkout_sha":"` + sha + `","user_username":"dev"}`,
			want: models.Event{Name: "push", Ref: "refs/heads/main", Sha: sha, Actor: "dev"},
		},
		{
			name: "push falls back to after", event: "Push Hook",
			body: `{"ref":"refs/heads/main","after":"` + sha + `"}`,
			want: models.Event{Name: "push", Ref: "refs/heads/main", Sha: sha},
		},
		{
			name: "tag push", event: "Tag Push Hook",
			body: `{"ref":"refs/tags/v1.0.0","checkout_sha":"` + sha + `"}`,
			want: models.Event{Name: "tag", Ref: "refs/tags/v1.0.0", Sha: sha},
		},
		{
			name: "deleted branch", event: "Push Hook",
			body: `{"ref":"refs/heads/gone","checkout_sha":null,"after":"` + zero + `"}`,
			want: models.Event{Name: "push", Ref: "refs/heads/gone", Ignore: models.ReasonRefDeleted},
		},
		{name: "merge request is ignored", event: "Merge Request Hook", body: `{}`, want: models.Event{Name: "merge_request", Ignore: models.ReasonEventNotSupported}},
		{name: "unknown event is ignored", event: "Note Hook", body: `{}`, want: models.Event{Name: "other", Ignore: models.ReasonEventNotSupported}},
		{name: "malformed json", event: "Push Hook", body: `{`, wantErr: true},
		{name: "bad sha", event: "Push Hook", body: `{"ref":"refs/heads/main","checkout_sha":"zz"}`, wantErr: true},
		{name: "bad ref", event: "Push Hook", body: `{"ref":"refs/pull/1","checkout_sha":"` + sha + `"}`, wantErr: true},
		{name: "tag ref on a push hook", event: "Push Hook", body: `{"ref":"refs/tags/v1","checkout_sha":"` + sha + `"}`, wantErr: true},
		{name: "branch ref on a tag hook", event: "Tag Push Hook", body: `{"ref":"refs/heads/main","checkout_sha":"` + sha + `"}`, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := sources.ParseGitLabEvent(gitlabRequest(string(secret), tc.event, tc.body), sources.Proof{})
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, ev)
		})
	}
}
