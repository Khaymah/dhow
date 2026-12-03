package runnersig_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Khaymah/dhow/internal/runnersig"
)

func FuzzMessagesAreUnambiguous(f *testing.F) {
	f.Add("https://dhow.example.com", "run-1", int32(1), []byte("sign"), []byte("enc"), "https://dhow.example.com", "run-1", int32(1), []byte("sign"), []byte("enc"))
	f.Add("a", "b", int32(1), []byte("cd"), []byte("e"), "ab", "", int32(1), []byte("c"), []byte("de"))
	f.Add("o", "r", int32(1), []byte{}, []byte{}, "o", "r", int32(2), []byte{}, []byte{})
	f.Add("", "", int32(0), []byte(nil), []byte(nil), "", "", int32(0), []byte{}, []byte{})
	f.Add("مصدر", "مشغل", int32(-1), []byte{0, 0, 0, 1}, []byte{0}, "مصدر", "مشغل", int32(-1), []byte{0, 0, 0}, []byte{1, 0})
	f.Fuzz(func(t *testing.T, originA, idA string, verA int32, sigA, encA []byte, originB, idB string, verB int32, sigB, encB []byte) {
		sameInputs := originA == originB && idA == idB && verA == verB && bytes.Equal(sigA, sigB) && bytes.Equal(encA, encB)
		check := func(name string, a, b []byte, same bool) {
			if bytes.Equal(a, b) != same {
				t.Fatalf("%s: equal messages=%v but equal inputs=%v", name, bytes.Equal(a, b), same)
			}
		}
		check("register", runnersig.RegisterMessage(originA, sigA, encA), runnersig.RegisterMessage(originB, sigB, encB),
			originA == originB && bytes.Equal(sigA, sigB) && bytes.Equal(encA, encB))
		check("auth", runnersig.AuthMessage(originA, verA, sigA), runnersig.AuthMessage(originB, verB, sigB),
			originA == originB && verA == verB && bytes.Equal(sigA, sigB))
		check("rotate", runnersig.RotateMessage(originA, idA, verA, sigA, encA), runnersig.RotateMessage(originB, idB, verB, sigB, encB), sameInputs)
		check("revoke", runnersig.RevokeMessage(originA, idA, verA), runnersig.RevokeMessage(originB, idB, verB),
			originA == originB && idA == idB && verA == verB)
		if bytes.Equal(runnersig.RotateMessage(originA, idA, verA, sigA, encA), runnersig.RevokeMessage(originA, idA, verA)) ||
			bytes.Equal(runnersig.AuthMessage(originA, verA, sigA), runnersig.RegisterMessage(originA, sigA, encA)) {
			t.Fatal("two kinds of message share a signed form")
		}
		featuresA, featuresB := strings.Fields(idA), strings.Fields(idB)
		featA := runnersig.AuthFeaturesMessage(originA, verA, sigA, featuresA)
		featB := runnersig.AuthFeaturesMessage(originB, verB, sigB, featuresB)
		sameFeatures := originA == originB && verA == verB && bytes.Equal(sigA, sigB) && strings.Join(featuresA, "\x00") == strings.Join(featuresB, "\x00") && len(featuresA) == len(featuresB)
		if bytes.Equal(featA, featB) != sameFeatures {
			t.Fatalf("auth with features: equal messages=%v but equal inputs=%v", bytes.Equal(featA, featB), sameFeatures)
		}
		if bytes.Equal(featA, runnersig.AuthMessage(originA, verA, sigA)) {
			t.Fatal("an auth message with features is the same as one without")
		}
	})
}

func FuzzParseKeys(f *testing.F) {
	f.Add(bytes.Repeat([]byte{1}, runnersig.SigningKeySize))
	f.Add(bytes.Repeat([]byte{2}, runnersig.EncryptionKeySize))
	f.Add([]byte{})
	f.Add(bytes.Repeat([]byte{0xff}, runnersig.EncryptionKeySize))
	f.Add(bytes.Repeat([]byte{0}, runnersig.SigningKeySize+1))
	f.Fuzz(func(t *testing.T, raw []byte) {
		before := bytes.Clone(raw)
		signing, err := runnersig.ParseSigningKey(raw)
		if (err == nil) != (len(raw) == runnersig.SigningKeySize) {
			t.Fatalf("a signing key of %d bytes: %v", len(raw), err)
		}
		if err == nil && len(raw) > 0 {
			raw[0] ^= 0xff
			if signing[0] == raw[0] {
				t.Fatal("a parsed signing key shares memory with its input")
			}
			raw[0] ^= 0xff
		}
		if _, err := runnersig.ParseEncryptionKey(raw); err == nil && len(raw) != runnersig.EncryptionKeySize {
			t.Fatalf("an encryption key of %d bytes was accepted", len(raw))
		}
		if !bytes.Equal(raw, before) {
			t.Fatal("a parser changed its input")
		}
		if runnersig.Verify(signing, raw, raw) {
			t.Fatal("a signature that is the message itself verified")
		}
	})
}
