package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTheCodeMatchesTheRFC6238SHA1Vector(t *testing.T) {
	secret := []byte("12345678901234567890")
	for step, want := range map[int64]string{1: "287082", 37037036: "081804", 37037037: "050471", 41152263: "005924"} {
		if got := totp(secret, step); got != want {
			t.Errorf("step %d: got %s, want %s", step, got, want)
		}
	}
}

func TestTheCheckWaitsOutTheRateLimitAndStopsOnOtherErrors(t *testing.T) {
	cases := map[string]struct {
		answers []int
		wantErr bool
		calls   int
	}{
		"limited twice then accepted":  {answers: []int{http.StatusTooManyRequests, http.StatusTooManyRequests, http.StatusOK}, calls: 3},
		"another error is not retried": {answers: []int{http.StatusConflict, http.StatusOK}, wantErr: true, calls: 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				status := tc.answers[calls]
				calls++
				w.WriteHeader(status)
				switch status {
				case http.StatusOK:
					_, _ = io.WriteString(w, `{"Success":true,"Data":{}}`)
				case http.StatusTooManyRequests:
					_, _ = io.WriteString(w, `{"Success":false,"Error":{"Code":"RATE_LIMITED"}}`)
				default:
					_, _ = io.WriteString(w, `{"Success":false,"Error":{"Code":"UPDATE_CHECK_OFF"}}`)
				}
			}))
			defer srv.Close()
			a := &api{base: srv.URL, origin: "https://dhow.test", client: srv.Client(), pause: time.Millisecond}
			_, err := a.check(time.Minute)
			if (err != nil) != tc.wantErr || calls != tc.calls {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
		})
	}
}
