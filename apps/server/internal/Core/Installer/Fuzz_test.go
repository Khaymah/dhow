package installer

import (
	"strings"
	"testing"
)

func FuzzParseAnswers(f *testing.F) {
	for _, s := range []string{
		minimalAnswers,
		"mode: compose\ndomain: dhow.example.com\nlang: AR\ndatabase:\n  mode: existing\n  url_file: /etc/dhow/db\nproxy:\n  kind: nginx\n  email: ops@example.com\n  trusted_proxies: 10.0.0.0/8\nfirewall: true\n",
		"mode: native\ndomain: \"dhow.example.com; }\\nserver {\"\n",
		"mode: native\ndomain: dhow.example.com\nproxy:\n  kind: caddy\n  email: \"a@b.c\\nimport evil\"\n",
		"mode: native\ndomain: dhow.example.com\nlisten_addr: \"0.0.0.0:99999\"\n",
		"mode: native\ndomain: dhow.example.com\npublic_url: http://dhow.example.com/\n",
		"mode: native\ndomain: مثال.com\n",
		"mode: native\ndomain: dhow.example.com\nunknown: 1\n",
		"mode: native\ndomain: dhow.example.com\n---\nmode: native\n",
		"",
		"[]",
		"mode: [native]\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data string) {
		a, err := ParseAnswers(strings.NewReader(data))
		if err != nil {
			return
		}
		if len(data) > maxAnswersBytes {
			t.Fatalf("answers of %d bytes were accepted", len(data))
		}
		if err := a.Validate(); err != nil {
			t.Fatalf("answers that parsed do not validate: %v", err)
		}
		if !hostnameRe.MatchString(a.Domain) || strings.ContainsAny(a.Domain, " \t\r\n;{}\"'\\$`#") {
			t.Fatalf("an unsafe domain was accepted: %q", a.Domain)
		}
		if strings.ContainsAny(a.Proxy.Email+a.PublicURL+a.ListenAddr+a.Proxy.TrustedProxies, "\r\n\x00") {
			t.Fatalf("a field with a line break was accepted: %+v", a)
		}
		if a.Proxy.Email != "" && strings.ContainsAny(a.Proxy.Email, " \t{};\"'\\$`") {
			t.Fatalf("an e-mail that can end a proxy directive was accepted: %q", a.Proxy.Email)
		}
		out, err := a.Marshal()
		if err != nil {
			t.Fatalf("answers that parsed cannot be written: %v", err)
		}
		back, err := ParseAnswers(strings.NewReader(string(out)))
		if err != nil {
			t.Fatalf("answers that were written are refused: %v\n%s", err, out)
		}
		again, err := back.Marshal()
		if err != nil || string(again) != string(out) {
			t.Fatalf("the written form is not stable: %q then %q", out, again)
		}
	})
}
