package identity_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/google/uuid"

	identity "github.com/Khaymah/dhow/apps/runner/internal/Identity"
)

func seedIdentity(f *testing.F) []byte {
	keys, err := identity.GenerateKeys()
	if err != nil {
		f.Fatal(err)
	}
	server, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		f.Fatal(err)
	}
	raw, err := identity.Marshal(&identity.Identity{
		Keys: keys, RunnerID: uuid.NewString(), OrganizationID: uuid.NewString(), ServerURL: "https://dhow.example.com",
		ServerOrigin: "https://dhow.example.com", ServerSigningKey: server, ServerKeyVersion: 1, KeyVersion: 1, Labels: []string{"dhow.os=linux"},
	})
	if err != nil {
		f.Fatal(err)
	}
	return raw
}

func FuzzParse(f *testing.F) {
	f.Add(seedIdentity(f))
	f.Add([]byte(`{"Version":1}`))
	f.Add([]byte(`{"Version":2,"SigningSeed":"AAAA","EncryptionKey":"AAAA"}`))
	f.Add([]byte(`not json`))
	f.Add([]byte(`{"Version":2,"Labels":null,"ServerSigningKey":null}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		id, err := identity.Parse(raw)
		if err != nil {
			known := errors.Is(err, identity.ErrCorrupt) || errors.Is(err, identity.ErrUnsupportedV) ||
				errors.Is(err, identity.ErrServerKey) || errors.Is(err, identity.ErrEncryptionKEM)
			if !known || id != nil {
				t.Fatalf("unexpected result for %q: %v", raw, err)
			}
			return
		}
		again, err := identity.Marshal(id)
		if err != nil {
			t.Fatalf("a parsed identity does not marshal: %v", err)
		}
		back, err := identity.Parse(again)
		if err != nil {
			t.Fatalf("a marshaled identity does not parse: %v", err)
		}
		if !id.SameKeys(back) || id.RunnerID != back.RunnerID || id.OrganizationID != back.OrganizationID ||
			id.KeyVersion != back.KeyVersion || id.ServerKeyVersion != back.ServerKeyVersion ||
			!bytes.Equal(id.ServerSigningKey, back.ServerSigningKey) {
			t.Fatalf("the round trip changed the identity")
		}
	})
}
