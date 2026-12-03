package settingspec_test

import (
	"strings"
	"testing"

	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
)

func FuzzParseSettings(f *testing.F) {
	f.Add("smtp.example.com", "587", "starttls", "user", "pass", "Dhow <dhow@example.com>", "instance-owner", "true", "100", "30", "1048576")
	f.Add("", "", "", "", "", "", "", "", "", "", "")
	f.Add("smtp.example.com", "0", "none", "u", "p", "dhow@example.com", "any-user", "maybe", "-1", "99999999999999999999", "0")
	f.Add("169.254.169.254", "65536", "tls", "u\r\nBcc: x", "p", "a@b.c\r\nBcc: x@y.z", "x", "1", "100000", "3650", "1073741824")
	f.Add("بريد.example", "465", "TLS", "مستخدم", "كلمة", "داو <dhow@example.com>", "ANY-USER", "T", "1", "1", "1048576")
	f.Add("a b", "٥٨٧", "starttls", "", "", "<>", "", " false ", " 5 ", " 5 ", " 5 ")
	f.Fuzz(func(t *testing.T, host, port, tls, user, pass, from, org, breached, limit, days, maxBytes string) {
		raw := settingspec.Raw{
			settingspec.EnvSMTPHost:              host,
			settingspec.EnvSMTPPort:              port,
			settingspec.EnvSMTPTLS:               tls,
			settingspec.EnvSMTPUsername:          user,
			settingspec.EnvSMTPPassword:          pass,
			settingspec.EnvSMTPFrom:              from,
			settingspec.EnvOrgCreation:           org,
			settingspec.EnvBreachedPasswordCheck: breached,
			settingspec.EnvRateLimitPublic:       limit,
			settingspec.EnvRateLimitInvitesUser:  limit,
			settingspec.EnvRateLimitInvitesOrg:   limit,
			settingspec.EnvLogRetentionDays:      days,
			settingspec.EnvJobLogMaxBytes:        maxBytes,
		}
		s, errs := settingspec.Parse(raw)
		for env, value := range raw {
			if e := settingspec.ValidateValue(env, value); e != nil && len(errs) == 0 && env != settingspec.EnvSMTPHost && env != settingspec.EnvSMTPFrom && env != settingspec.EnvSMTPUsername {
				t.Fatalf("Parse accepted the whole set but ValidateValue refuses %s=%q: %s", env, value, e.Message)
			}
		}
		if len(errs) > 0 {
			if s != (settingspec.Settings{}) {
				t.Fatal("Parse returned settings together with errors")
			}
			return
		}
		if s.RateLimits.Public < 1 || s.RateLimits.Public > settingspec.RateLimitUpperBound ||
			s.RateLimits.InvitesUser < 1 || s.RateLimits.InvitesUser > settingspec.RateLimitUpperBound ||
			s.RateLimits.InvitesOrg < 1 || s.RateLimits.InvitesOrg > settingspec.RateLimitUpperBound {
			t.Fatalf("a rate limit is outside its bounds: %+v", s.RateLimits)
		}
		if s.Logs.RetentionDays < 1 || s.Logs.RetentionDays > settingspec.LogRetentionMax ||
			s.Logs.JobLogMaxBytes < settingspec.JobLogMaxBytesMin || s.Logs.JobLogMaxBytes > settingspec.JobLogMaxBytesMax {
			t.Fatalf("a log limit is outside its bounds: %+v", s.Logs)
		}
		if s.OrgCreation != settingspec.OrgCreationInstanceOwner && s.OrgCreation != settingspec.OrgCreationAnyUser {
			t.Fatalf("an unknown organization policy: %q", s.OrgCreation)
		}
		m := s.Mail
		if m.Port < 1 || m.Port > 65535 {
			t.Fatalf("a mail port outside its range: %d", m.Port)
		}
		if strings.ContainsAny(m.Host+m.Username+m.Password+m.From.Name+m.From.Address, "\r\n\x00") {
			t.Fatalf("a mail setting carries a line break or NUL: %+v", m)
		}
		if m.Host != "" && (m.From.Address == "" || settingspec.BlockedHost(m.Host)) {
			t.Fatalf("a relay without a sender, or a blocked relay, was accepted: %+v", m)
		}
		if m.TLS == settingspec.SMTPTLSNone && m.Password != "" {
			t.Fatal("a password would be sent over a plain connection")
		}
	})
}
