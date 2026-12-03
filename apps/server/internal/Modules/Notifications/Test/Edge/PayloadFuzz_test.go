package edge_test

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	notifications "github.com/Khaymah/dhow/apps/server/internal/Modules/Notifications"
)

const maxPayloadField = 120

func FuzzNotificationPayload(f *testing.F) {
	for _, s := range []string{
		`{"EventId":"e1","Time":"2026-12-03T00:00:00Z","Project":"داو","Run":7}`,
		`{"EventId":"e1","Project":"a\nb\u0000c\u007fd"}`,
		`{"Project":"` + strings.Repeat("x", 5000) + `"}`,
		`{"Project":"` + strings.Repeat("ا", 5000) + `"}`,
		`{"Run":9223372036854775807}`,
		`{"Run":1e400}`,
		`{"Run":"7"}`,
		`{"Project":"\ud800"}`,
		`{"Unknown":1}`,
		`[]`,
		`null`,
		``,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		p, err := notifications.DecodePayload(raw)
		if err != nil {
			return
		}
		first, err := p.Encode()
		if err != nil {
			t.Fatalf("a payload that decoded cannot be encoded: %v", err)
		}
		again, err := notifications.DecodePayload(first)
		if err != nil {
			t.Fatalf("an encoded payload cannot be decoded: %v", err)
		}
		second, err := again.Encode()
		if err != nil || !bytes.Equal(first, second) {
			t.Fatalf("the encoded form is not stable: %q then %q", first, second)
		}
		for _, field := range []string{again.Project, again.Environment, again.Ref, again.Runner, again.Browser, again.Release} {
			if strings.ContainsAny(field, "\x00\n\r\t\x7f") {
				t.Fatalf("a control character survived in %q", field)
			}
			if utf8.RuneCountInString(field) > maxPayloadField {
				t.Fatalf("a field is longer than %d characters: %q", maxPayloadField, field)
			}
		}
	})
}

func FuzzNotificationSignature(f *testing.F) {
	now := time.Unix(1_800_000_000, 0)
	secret := notifications.SecretPrefix + strings.Repeat("a", 43)
	good := notifications.Sign(secret, now, []byte(`{"a":1}`))
	f.Add(secret, good, strconv.FormatInt(now.Unix(), 10), []byte(`{"a":1}`), int64(0))
	f.Add(secret, good, "+"+strconv.FormatInt(now.Unix(), 10), []byte(`{"a":1}`), int64(0))
	f.Add(secret, good, " "+strconv.FormatInt(now.Unix(), 10), []byte(`{"a":1}`), int64(0))
	f.Add(secret, good, strconv.FormatInt(now.Unix(), 10), []byte(`{"a":2}`), int64(0))
	f.Add(secret, good, strconv.FormatInt(now.Unix(), 10), []byte(`{"a":1}`), int64(301))
	f.Add(secret, good, strconv.FormatInt(now.Unix(), 10), []byte(`{"a":1}`), int64(-301))
	f.Add(secret, good, "9223372036854775807", []byte{}, int64(0))
	f.Add(secret, good, "-9223372036854775808", []byte{}, int64(0))
	f.Add("", "", "", []byte(nil), int64(0))
	f.Add(secret, strings.ToUpper(good), strconv.FormatInt(now.Unix(), 10), []byte(`{"a":1}`), int64(0))
	f.Fuzz(func(t *testing.T, secret, header, timestamp string, body []byte, skew int64) {
		at := now.Add(time.Duration(skew%3600) * time.Second)
		if !notifications.Verify(secret, header, timestamp, body, at) {
			return
		}
		seconds, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			t.Fatalf("a timestamp that is not a number verified: %q", timestamp)
		}
		if d := at.Sub(time.Unix(seconds, 0)); d > notifications.ReplayWindow || d < -notifications.ReplayWindow {
			t.Fatalf("a signature outside the replay window verified: %s", d)
		}
		if header != notifications.Sign(secret, time.Unix(seconds, 0), body) {
			t.Fatal("a header that is not the signature of the body verified")
		}
		if notifications.Verify(secret, header, timestamp, append(bytes.Clone(body), 0), at) {
			t.Fatal("the same signature verified a different body")
		}
		if notifications.Verify(secret+"x", header, timestamp, body, at) {
			t.Fatal("the same signature verified under a different secret")
		}
	})
}
