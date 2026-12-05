package unit_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
)

func newKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, bits)
	require.NoError(t, err)
	return key
}

func pkcs1(key *rsa.PrivateKey) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

func pkcs8(t *testing.T, key *rsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func TestTheAppTokenIsRS256WithTheAppIdAndAShortLifetimeAndVerifiesWithThePublicKey(t *testing.T) {
	key := newKey(t, 2048)
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	token, err := sources.SignAppJWT(key, 424242, at)
	require.NoError(t, err)

	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	enc := base64.RawURLEncoding
	headerRaw, err := enc.DecodeString(parts[0])
	require.NoError(t, err)
	claimsRaw, err := enc.DecodeString(parts[1])
	require.NoError(t, err)
	sig, err := enc.DecodeString(parts[2])
	require.NoError(t, err)

	var header map[string]string
	require.NoError(t, json.Unmarshal(headerRaw, &header))
	assert.Equal(t, map[string]string{"alg": "RS256", "typ": "JWT"}, header)

	var claims map[string]int64
	require.NoError(t, json.Unmarshal(claimsRaw, &claims))
	assert.Equal(t, int64(424242), claims["iss"])
	assert.Equal(t, at.Add(-time.Minute).Unix(), claims["iat"])
	assert.Equal(t, at.Add(9*time.Minute).Unix(), claims["exp"])
	assert.Len(t, claims, 3)
	assert.LessOrEqual(t, claims["exp"]-claims["iat"], int64(10*60), "GitHub refuses a token that lives longer than ten minutes")

	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	require.NoError(t, rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig))
	tampered := sha256.Sum256([]byte(parts[0] + "." + parts[1] + "x"))
	assert.Error(t, rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, tampered[:], sig))
}

func TestAPrivateKeyIsAcceptedInBothPEMFormsAndOnlyWhenItIsRSAOfAtLeast2048Bits(t *testing.T) {
	key := newKey(t, 2048)
	small := newKey(t, 1024)
	other := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("not a key")})

	for name, raw := range map[string][]byte{"pkcs1": pkcs1(key), "pkcs8": pkcs8(t, key)} {
		got, err := sources.ParsePrivateKey(raw)
		require.NoError(t, err, name)
		assert.True(t, got.Equal(key), name)
	}
	for name, raw := range map[string][]byte{
		"empty": nil, "text": []byte("hello"), "garbage block": other, "too small": pkcs1(small), "small pkcs8": pkcs8(t, small),
	} {
		_, err := sources.ParsePrivateKey(raw)
		assert.ErrorIs(t, err, sources.ErrPrivateKey, name)
	}
}

func githubRequest(key []byte, event, delivery, body string) sources.WebhookRequest {
	h := http.Header{}
	h.Set(sources.HeaderHubSignature, "sha256="+sign(key, body))
	h.Set(sources.HeaderGitHubDelivery, delivery)
	h.Set(sources.HeaderGitHubEvent, event)
	return sources.WebhookRequest{Header: h, Body: []byte(body), Secret: key, Now: now}
}

func TestAGitHubDeliveryIsAcceptedOnlyWithTheSecretsSignatureOfTheRawBody(t *testing.T) {
	body := `{"zen":"keep it logically awesome"}`
	proof, err := sources.VerifyGitHubWebhook(githubRequest(secret, "ping", "delivery-1", body))
	require.NoError(t, err)
	assert.Equal(t, "delivery-1", proof.DeliveryID)

	wrong := githubRequest(other, "ping", "delivery-1", body)
	wrong.Secret = secret
	_, err = sources.VerifyGitHubWebhook(wrong)
	assert.ErrorIs(t, err, sources.ErrSignature)

	changed := githubRequest(secret, "ping", "delivery-1", body)
	changed.Body = []byte(body + " ")
	_, err = sources.VerifyGitHubWebhook(changed)
	assert.ErrorIs(t, err, sources.ErrSignature)

	bare := githubRequest(secret, "ping", "delivery-1", body)
	bare.Header.Set(sources.HeaderHubSignature, sign(secret, body))
	_, err = sources.VerifyGitHubWebhook(bare)
	assert.ErrorIs(t, err, sources.ErrSignature)

	none := githubRequest(secret, "ping", "delivery-1", body)
	none.Header.Del(sources.HeaderHubSignature)
	_, err = sources.VerifyGitHubWebhook(none)
	assert.ErrorIs(t, err, sources.ErrSignature)

	empty := githubRequest(secret, "ping", "delivery-1", body)
	empty.Secret = nil
	_, err = sources.VerifyGitHubWebhook(empty)
	assert.ErrorIs(t, err, sources.ErrSignature)
}

func TestAGitHubDeliveryNeedsAWellFormedDeliveryId(t *testing.T) {
	body := `{}`
	for name, delivery := range map[string]string{"missing": "", "spaces": "a b", "too long": strings.Repeat("a", 200), "newline": "a\nb"} {
		req := githubRequest(secret, "push", "x", body)
		req.Header.Set(sources.HeaderGitHubDelivery, delivery)
		if delivery == "" {
			req.Header.Del(sources.HeaderGitHubDelivery)
		}
		_, err := sources.VerifyGitHubWebhook(req)
		assert.ErrorIs(t, err, sources.ErrDeliveryID, name)
	}
}
