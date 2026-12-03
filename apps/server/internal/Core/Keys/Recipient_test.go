package keys_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"filippo.io/age"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
)

func FuzzParseRecipient(f *testing.F) {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		f.Fatal(err)
	}
	public := identity.Recipient().String()
	for _, s := range []string{
		public,
		identity.String(),
		strings.ToLower(identity.String()),
		" " + identity.String(),
		public + "\n",
		public + " " + public,
		public + "\n" + public,
		"# " + public,
		public[:len(public)-1],
		public + "x",
		strings.ToUpper(public),
		"age1",
		"age1" + strings.Repeat("q", 5000),
		"age1pq1" + strings.Repeat("q", 100),
		"",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		recipient, err := keys.ParseRecipient(s)
		if err != nil {
			if recipient != nil {
				t.Fatal("ParseRecipient returned a recipient together with an error")
			}
			if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(s)), "AGE-SECRET-KEY-") && !errors.Is(err, keys.ErrRecipientSecret) {
				t.Fatalf("a private key was refused for another reason: %v", err)
			}
			return
		}
		if recipient == nil {
			t.Fatal("no recipient and no error")
		}
		if !strings.HasPrefix(s, "age1") || strings.ContainsAny(s, " \t\r\n#") || len(s) > 4096 {
			t.Fatalf("a recipient of the wrong shape was accepted: %q", s)
		}
		if strings.Contains(strings.ToUpper(s), "AGE-SECRET-KEY-") {
			t.Fatalf("a private key was accepted as a recipient: %q", s)
		}
		if named, ok := recipient.(fmt.Stringer); ok {
			if _, err := keys.ParseRecipient(named.String()); err != nil {
				t.Fatalf("the canonical form of a recipient is refused: %v", err)
			}
		}
	})
}
