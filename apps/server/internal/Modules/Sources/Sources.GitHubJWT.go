package sources

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"time"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

const minRSABits = 2048

var ErrPrivateKey = errors.New("the GitHub App private key is not a usable RSA key")

func ParsePrivateKey(raw []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, ErrPrivateKey
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return checkKey(key)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, ErrPrivateKey
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, ErrPrivateKey
	}
	return checkKey(key)
}

func checkKey(key *rsa.PrivateKey) (*rsa.PrivateKey, error) {
	if key.N.BitLen() < minRSABits || key.Validate() != nil {
		return nil, ErrPrivateKey
	}
	return key, nil
}

func SignAppJWT(key *rsa.PrivateKey, appID int64, now time.Time) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		return "", fmt.Errorf("encode the token header: %w", err)
	}
	claims, err := json.Marshal(map[string]int64{
		"iat": now.Add(-config.GitHubJWTBackdate).Unix(), "exp": now.Add(config.GitHubJWTLifetime).Unix(), "iss": appID,
	})
	if err != nil {
		return "", fmt.Errorf("encode the token claims: %w", err)
	}
	enc := base64.RawURLEncoding
	input := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign the token: %w", err)
	}
	return input + "." + enc.EncodeToString(sig), nil
}
