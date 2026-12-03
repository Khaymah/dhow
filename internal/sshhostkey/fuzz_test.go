package sshhostkey_test

import (
	"bytes"
	"crypto/ed25519"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Khaymah/dhow/internal/sshhostkey"
)

func seedLine(t testing.TB, seed byte) string {
	t.Helper()
	pub := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize)).Public().(ed25519.PublicKey)
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return sshhostkey.AuthorizedLine(key)
}

func FuzzParse(f *testing.F) {
	one, two := seedLine(f, 1), seedLine(f, 2)
	for _, s := range []string{
		one,
		one + " root@host",
		"example.com " + one,
		"@cert-authority *.example.com " + one,
		"# comment\n\n" + one + "\n",
		one + "\n" + two,
		strings.ReplaceAll(one, "\n", "") + "\r\n",
		"ssh-ed25519",
		"ssh-ed25519 !!!!",
		"ssh-rsa AAAA",
		"ecdsa-sha2-nistp256 AAAA",
		"",
		"\n\n\n",
		strings.Repeat(one+"\n", 20),
		strings.Repeat("a", sshhostkey.MaxPasteBytes+1),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, pasted string) {
		key, err := sshhostkey.Parse(pasted)
		if err != nil {
			if key != nil {
				t.Fatal("Parse returned a key together with an error")
			}
			return
		}
		if len(pasted) > sshhostkey.MaxPasteBytes {
			t.Fatalf("a paste of %d bytes was accepted", len(pasted))
		}
		line := sshhostkey.AuthorizedLine(key)
		if strings.ContainsAny(line, "\r\n") {
			t.Fatalf("the canonical line spans lines: %q", line)
		}
		again, err := sshhostkey.Parse(line)
		if err != nil || !bytes.Equal(again.Marshal(), key.Marshal()) {
			t.Fatalf("a key changed in a round trip: %q then %v", line, err)
		}
		if sshhostkey.AuthorizedLine(again) != line {
			t.Fatal("the canonical line is not stable")
		}
		if sshhostkey.Fingerprint(line) != ssh.FingerprintSHA256(key) {
			t.Fatal("the fingerprint of the canonical line differs from the key's own")
		}
	})
}
