package mailer

import (
	"bytes"
	"io"
	"mime"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var builtHeaders = map[string]bool{
	"From": true, "To": true, "Subject": true, "Date": true, "Message-Id": true, "Mime-Version": true,
	"Content-Type": true, "Content-Transfer-Encoding": true, "Auto-Submitted": true,
}

func FuzzBuildMessage(f *testing.F) {
	f.Add("Dhow", "dhow@example.com", "user@example.com", "Hello", "line one\nline two\n")
	f.Add("داو", "dhow@example.com", "مستخدم <user@example.com>", "رسالة تجريبية", "مرحبا\n.\n..dot\n")
	f.Add("Dhow", "dhow@example.com", "user@example.com", "x\r\nBcc: evil@example.com", "body")
	f.Add("Dhow\r\nBcc: e@e.e", "dhow@example.com", "user@example.com", "x", "body")
	f.Add("Dhow", "dhow@example.com", "user@example.com\r\nBcc: e@e.e", "x", "body")
	f.Add("Dhow", "dhow@example.com", "\"a\\\r\nb\"@example.com", "x", "body")
	f.Add("", "no-at-sign", "user@example.com", "", "")
	f.Add("Dhow", "dhow@example.com", "user@example.com", strings.Repeat("ا", 400), strings.Repeat("x", 5000)+"\r\n\r\n.\r\n")
	f.Add("Dhow", "dhow@example.com", "user@example.com", "x\x00y", "a\rb\r\nc")
	f.Fuzz(func(t *testing.T, name, address, to, subject, body string) {
		now := time.Unix(1_800_000_000, 0)
		raw, err := build(netmail.Address{Name: name, Address: address}, Message{To: to, Subject: subject, Body: body}, now)
		if err != nil {
			if raw != nil {
				t.Fatal("build returned a message together with an error")
			}
			return
		}
		parsed, err := netmail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("a built message cannot be read back: %v", err)
		}
		for key, values := range parsed.Header {
			if !builtHeaders[key] || len(values) != 1 {
				t.Fatalf("an unexpected or repeated header %q: %q", key, values)
			}
		}
		recipients, err := parsed.Header.AddressList("To")
		if err != nil || len(recipients) != 1 {
			t.Fatalf("the To header does not hold exactly one address: %v %v", recipients, err)
		}
		if utf8.ValidString(subject) && !strings.ContainsAny(subject, "\x00") {
			decoded, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
			if err != nil || strings.TrimSpace(decoded) != strings.TrimSpace(subject) {
				t.Fatalf("the subject changed: %q then %q (%v)", subject, decoded, err)
			}
		}
		text, err := io.ReadAll(quotedprintable.NewReader(parsed.Body))
		if err != nil {
			t.Fatalf("the body is not valid quoted-printable: %v", err)
		}
		flat := func(v string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(v) }
		if flat(string(text)) != flat(body) {
			t.Fatalf("the body changed: %q then %q", body[:min(len(body), 40)], text[:min(len(text), 40)])
		}
	})
}
