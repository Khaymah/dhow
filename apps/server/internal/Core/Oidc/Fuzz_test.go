package oidcauth_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	oidcauth "github.com/Khaymah/dhow/apps/server/internal/Core/Oidc"
)

func FuzzEmailVerifiedClaim(f *testing.F) {
	for _, seed := range []string{`true`, `false`, `"true"`, `"True"`, `1`, `"1"`, `null`, ``, `{"a":1}`, `[true]`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		got := oidcauth.Truthy(json.RawMessage(raw))
		var b bool
		var s string
		want := (json.Unmarshal(raw, &b) == nil && b) || (json.Unmarshal(raw, &s) == nil && s == "true")
		if got != want {
			t.Fatalf("email_verified %q read as %t", raw, got)
		}
	})
}

func FuzzAcceptedEmail(f *testing.F) {
	f.Add("sara@example.com", true, "OTHER@Example.com", false, "example.com")
	f.Add("sara@sub.example.com", true, "", false, "example.com")
	f.Add("sara@EXAMPLE.com", true, "x@evil.com", true, "example.com")
	f.Add("a@b@example.com", true, "", false, "example.com")
	f.Add(" sara@example.com ", false, "s@example.com", true, "")
	f.Fuzz(func(t *testing.T, first string, firstVerified bool, second string, secondVerified bool, domain string) {
		id := oidcauth.Identity{Issuer: "https://idp.example", Subject: "1", Emails: []oidcauth.Email{
			{Address: first, Verified: firstVerified, Primary: true}, {Address: second, Verified: secondVerified},
		}}
		var allowed []string
		if domain != "" {
			allowed = []string{strings.ToLower(domain)}
		}
		email, ok := oidcauth.AcceptedEmail(id, allowed)
		if !ok {
			if len(allowed) == 0 {
				t.Fatal("without a domain list every identity is accepted")
			}
			return
		}
		if email == "" {
			if len(allowed) != 0 {
				t.Fatal("a domain list accepted an identity without an email")
			}
			return
		}
		if email != strings.ToLower(strings.TrimSpace(email)) || strings.Count(email, "@") != 1 {
			t.Fatalf("accepted %q, which is not one normalized address", email)
		}
		verified := false
		for _, e := range id.Emails {
			if e.Verified && strings.ToLower(strings.TrimSpace(e.Address)) == email {
				verified = true
			}
		}
		if !verified {
			t.Fatalf("accepted %q, which is not a verified email of the identity", email)
		}
		if len(allowed) > 0 && !slices.Contains(allowed, email[strings.LastIndexByte(email, '@')+1:]) {
			t.Fatalf("accepted %q outside the allowed domain %q", email, domain)
		}
	})
}

type routedGitHub struct {
	user, emails []byte
}

func (r routedGitHub) RoundTrip(req *http.Request) (*http.Response, error) {
	body := []byte(`{"access_token":"tok","token_type":"bearer"}`)
	switch {
	case strings.HasSuffix(req.URL.Path, "/user/emails"):
		body = r.emails
	case strings.HasSuffix(req.URL.Path, "/user"):
		body = r.user
	}
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(string(body))), Request: req,
	}, nil
}

func FuzzGitHubIdentity(f *testing.F) {
	f.Add([]byte(`{"id":7,"login":"sara","name":"Sara"}`), []byte(`[{"email":"sara@example.com","primary":true,"verified":true}]`))
	f.Add([]byte(`{"id":0,"login":"x"}`), []byte(`[]`))
	f.Add([]byte(`{"id":"7","login":"x"}`), []byte(`null`))
	f.Add([]byte(`{"id":9223372036854775807,"login":"\u0000"}`), []byte(`{"email":1}`))
	f.Add([]byte(`[]`), []byte(`[{"email":"  ","verified":true},{"email":"a@b.c","verified":"yes"}]`))
	f.Fuzz(func(t *testing.T, user, emails []byte) {
		cfg := config.OIDCProvider{ID: "github", Kind: config.OIDCKindGitHub, Issuer: "https://ghe.example.com", ClientID: "id", ClientSecret: "secret"}
		p := oidcauth.NewGitHub(cfg, &http.Client{Transport: routedGitHub{user: user, emails: emails}})
		id, err := p.Exchange(context.Background(), "code", oidcauth.Flow{RedirectURL: "https://dhow.example.com/cb", Verifier: "verifier"})
		if err != nil {
			return
		}
		if n, perr := strconv.ParseInt(id.Subject, 10, 64); perr != nil || n <= 0 {
			t.Fatalf("subject %q is not a positive numeric id", id.Subject)
		}
		if len(id.Emails) > 100 {
			t.Fatalf("%d emails kept", len(id.Emails))
		}
		for _, e := range id.Emails {
			if e.Address == "" || e.Address != strings.TrimSpace(e.Address) {
				t.Fatalf("email %q is empty or untrimmed", e.Address)
			}
		}
		if oidcauth.CleanLogin(id.Login) != id.Login {
			t.Fatalf("login %q is not clean", id.Login)
		}
	})
}
