package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScalesAreComplete(t *testing.T) {
	for _, name := range []string{scaleFull, scaleSmall} {
		s, err := scaleFor(name)
		if err != nil {
			t.Fatal(err)
		}
		if s.SSEUsers <= 0 || s.LogJobs <= 0 || s.WebhookRequests <= 0 || s.ArtifactOrgs <= 0 || s.OutboxItems <= 0 || s.RunnerCount <= 0 || s.LoginWave <= 0 {
			t.Fatalf("%s leaves a number at zero: %+v", name, s)
		}
		if s.LogMaxBytes < 1<<20 {
			t.Fatalf("%s sets DHOW_JOB_LOG_MAX_BYTES under the server minimum of 1 MiB", name)
		}
	}
	full, _ := scaleFor(scaleFull)
	if full.OutboxItems != 10000 {
		t.Fatalf("the full scale must put 10,000 notifications in the outbox, got %d", full.OutboxItems)
	}
	if _, err := scaleFor("huge"); err == nil {
		t.Fatal("an unknown scale must be refused")
	}
}

func TestSelectScenarios(t *testing.T) {
	all, err := selectScenarios("all")
	if err != nil || len(all) != 7 {
		t.Fatalf("got %d scenarios, err %v", len(all), err)
	}
	two, err := selectScenarios("sse, login")
	if err != nil || len(two) != 2 || two[0].Name != "sse" || two[1].Name != "login" {
		t.Fatalf("got %v, err %v", two, err)
	}
	if _, err := selectScenarios("sse,nope"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("an unknown name must be refused by name, got %v", err)
	}
}

func TestMemberPlan(t *testing.T) {
	scale, _ := scaleFor(scaleSmall)
	only, _ := selectScenarios("webhooks")
	members, admins := memberPlan(only, scale)
	if members != memberFloor || admins != 0 {
		t.Fatalf("got %d members and %d admins", members, admins)
	}
	mixed, _ := selectScenarios("logs,login")
	members, admins = memberPlan(mixed, scale)
	if members != scale.LoginWave || admins != scale.LogJobs {
		t.Fatalf("got %d members and %d admins", members, admins)
	}
}

func TestDatabaseGuard(t *testing.T) {
	tests := []struct {
		url string
		ok  bool
	}{
		{"postgres://u:p@127.0.0.1:5432/dhow_test?sslmode=disable", true},
		{"postgres://u:p@127.0.0.1:5432/dhow_load", true},
		{"postgres://u:p@127.0.0.1:5432/dhow", false},
		{"postgres://u:p@127.0.0.1:5432/", false},
		{"postgres://u:p@127.0.0.1:5432/prod_test_backup", false},
	}
	for _, tc := range tests {
		err := guardedDatabase(tc.url)
		if (err == nil) != tc.ok {
			t.Errorf("%s: got %v, want ok=%v", tc.url, err, tc.ok)
		}
		if err != nil && strings.Contains(err.Error(), "u:p") {
			t.Errorf("the error leaks the credentials: %v", err)
		}
	}
}

func TestParseStatCPU(t *testing.T) {
	line := "4242 (dhow server) S 1 4242 4242 0 -1 4194560 100 0 0 0 150 50 0 0 20 0 8 0 1000 1000 1000 18446744073709551615"
	got, err := parseStatCPU(line)
	if err != nil || got != 2.0 {
		t.Fatalf("got %v, %v; want 2 seconds from 150 user and 50 system ticks", got, err)
	}
	for _, bad := range []string{"", "1 (x) S 1", "1 (x) S 1 2 3 4 5 6 7 8 9 10 a b"} {
		if _, err := parseStatCPU(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestSignDhowMatchesTheServerRule(t *testing.T) {
	got := signDhow("secret", 1700000000, []byte("body"))
	if !strings.HasPrefix(got, "t=1700000000,v1=") {
		t.Fatalf("got %q", got)
	}
	again := signDhow("secret", 1700000000, []byte("body"))
	other := signDhow("secret2", 1700000000, []byte("body"))
	if got != again || got == other {
		t.Fatal("a signature must be stable for one secret and differ between secrets")
	}
	if len(strings.TrimPrefix(got, "t=1700000000,v1=")) != 64 {
		t.Fatal("v1 must be 64 hex characters")
	}
}

func TestWebhookBodiesAndAddressesAreUnique(t *testing.T) {
	bodies, networks := map[string]bool{}, map[string]bool{}
	for i := range 3000 {
		b := string(webhookBody(i))
		if bodies[b] {
			t.Fatalf("body %d repeats", i)
		}
		bodies[b] = true
		var parsed struct{ Ref, Sha string }
		if err := json.Unmarshal([]byte(b), &parsed); err != nil || len(parsed.Sha) != 40 {
			t.Fatalf("body %d is not a push payload: %s", i, b)
		}
		net := strings.Join(strings.Split(hookClientIP(i), ".")[:3], ".")
		networks[net] = true
	}
	if len(networks) != 3000/netsPerOctet {
		t.Fatalf("each %d requests must share one /24, got %d networks for 3000 requests", netsPerOctet, len(networks))
	}
}

func TestSlowReaderDeliversEverythingAtItsPace(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 40)
	r := &slowReader{data: data, chunk: 10, pause: 20 * time.Millisecond}
	start := time.Now()
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("got %d bytes, err %v", len(got), err)
	}
	if took := time.Since(start); took < 3*20*time.Millisecond {
		t.Fatalf("four chunks must take at least three pauses, took %s", took)
	}
}

func TestNewArtifactDigestMatchesBody(t *testing.T) {
	a, err := newArtifact(1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(a.Body)
	if hex.EncodeToString(sum[:]) != a.Digest || len(a.Sha) != 40 {
		t.Fatal("the digest must be the SHA-256 of the body and the Sha 40 hex characters")
	}
	b, _ := newArtifact(2, 4096)
	if a.Digest == b.Digest {
		t.Fatal("two artifacts must never share a digest, or the second would be answered as a duplicate")
	}
}

func TestExpectedLimits(t *testing.T) {
	tests := []struct {
		users, max, want int
	}{
		{12, 100, 10},
		{60, 2000, 200},
		{3, 2000, 15},
		{100, 50, 10},
	}
	for _, tc := range tests {
		if got := sseExpectedAccepted(tc.users, tc.max); got != tc.want {
			t.Errorf("users %d max %d: got %d, want %d", tc.users, tc.max, got, tc.want)
		}
	}
	if ingestExpected(2) != 4 || ingestExpected(5) != 8 || ingestExpected(10) != 8 {
		t.Fatal("uploads allowed at once must be min(2 per organization, 8 in all)")
	}
}

func TestJudgeSSE(t *testing.T) {
	scale := loadScale{SSEUsers: 12, SSEMaxStreams: 100}
	var opens []sseOpen
	for u := range 12 {
		for a := range 6 {
			o := sseOpen{User: u, Status: http.StatusTooManyRequests, Code: "TOO_MANY_STREAMS", Retry: "5"}
			if u < 2 && a < 5 {
				o.Status, o.Code = http.StatusOK, ""
			}
			opens = append(opens, o)
		}
	}
	var good ScenarioResult
	judgeSSE(&good, scale, opens, sseOpen{Status: http.StatusOK})
	if !good.OK() {
		t.Fatalf("the documented behaviour must pass: %v", good.Failed())
	}
	opens[0].Status, opens[0].Code = http.StatusInternalServerError, ""
	var bad ScenarioResult
	judgeSSE(&bad, scale, opens, sseOpen{Status: http.StatusTooManyRequests})
	if bad.OK() || len(bad.Failed()) < 3 {
		t.Fatalf("a 500, a missing slot and a leaked slot must all fail: %v", bad.Failed())
	}
}

func TestJudgeWebhooks(t *testing.T) {
	mk := func(status int, ms int, n int) []hit {
		out := make([]hit, n)
		for i := range out {
			out[i] = hit{Status: status, Took: time.Duration(ms) * time.Millisecond}
		}
		return out
	}
	good := floodResult{Hits: append(mk(http.StatusAccepted, 20, 90), mk(http.StatusTooManyRequests, 1, 10)...), Wall: time.Second}
	bad := floodResult{Hits: append(mk(http.StatusUnauthorized, 4, 50), mk(http.StatusTooManyRequests, 1, 50)...), Wall: time.Second}
	var ok ScenarioResult
	judgeWebhooks(&ok, good, bad, hit{Status: http.StatusOK})
	if !ok.OK() {
		t.Fatalf("got %v", ok.Failed())
	}
	last := ok.Metrics[len(ok.Metrics)-1]
	if last.Name != "refused p50 / accepted p50" || last.Value != 0.2 || last.Over() {
		t.Fatalf("a refusal 5x cheaper must be reported as 0.2 and under the limit: %+v", last)
	}
	leaked := floodResult{Hits: append(mk(http.StatusAccepted, 20, 1), mk(http.StatusUnauthorized, 4, 9)...)}
	var wrong ScenarioResult
	judgeWebhooks(&wrong, good, leaked, hit{Status: http.StatusOK})
	if wrong.OK() {
		t.Fatal("a wrong signature that was accepted must fail the scenario")
	}
	var slowRefusal ScenarioResult
	judgeWebhooks(&slowRefusal, good, floodResult{Hits: mk(http.StatusUnauthorized, 40, 10)}, hit{Status: http.StatusOK})
	if !slowRefusal.OK() || !slowRefusal.Metrics[len(slowRefusal.Metrics)-1].Over() {
		t.Fatal("a refusal slower than the acceptance is reported, and never fails the run")
	}
}

func TestJudgeArtifacts(t *testing.T) {
	ups := func(statuses ...int) []upload {
		out := make([]upload, len(statuses))
		for i, s := range statuses {
			out[i] = upload{Org: i / 2, Status: s, Code: "INGEST_BUSY", Retry: "30"}
		}
		return out
	}
	created, busy := http.StatusCreated, http.StatusServiceUnavailable
	var ok ScenarioResult
	judgeArtifacts(&ok, 2, ups(created, created, created, created, busy, busy), ups(created, created), ups(created), time.Second, 1<<20)
	if !ok.OK() {
		t.Fatalf("got %v", ok.Failed())
	}
	var over ScenarioResult
	judgeArtifacts(&over, 2, ups(created, created, created, busy, busy, busy), ups(created, created, created), ups(busy), time.Second, 1<<20)
	if over.OK() {
		t.Fatal("three uploads of one organization at once, and a stuck slot, must fail")
	}
}

func TestJudgeOutbox(t *testing.T) {
	snap := func(p, s, d int, attempts int64) outboxSnap {
		return outboxSnap{Pending: p, Sent: s, Dead: d, Attempts: attempts, TableBytes: 1 << 20}
	}
	fail := outboxMode{Name: "fails", Path: "/fail"}
	obs := outboxObservation{Window: 10 * time.Second, Samples: []outboxSnap{snap(100, 0, 0, 0), snap(100, 0, 0, 50)}}
	var ok ScenarioResult
	judgeOutbox(&ok, fail, 100, obs, receiverView{Hits: 12, Peak: 2}, 100, 100)
	if !ok.OK() {
		t.Fatalf("got %v", ok.Failed())
	}
	lost := outboxObservation{Window: time.Second, Samples: []outboxSnap{snap(100, 0, 0, 0), snap(99, 0, 0, 5)}}
	var bad ScenarioResult
	judgeOutbox(&bad, fail, 100, lost, receiverView{Hits: 5, Peak: 9}, 100, 100)
	if len(bad.Failed()) != 2 {
		t.Fatalf("a lost row and a broken concurrency limit must both fail: %v", bad.Failed())
	}
	sentOnFail := outboxObservation{Window: time.Second, Samples: []outboxSnap{snap(99, 1, 0, 1)}}
	var phantom ScenarioResult
	judgeOutbox(&phantom, fail, 100, sentOnFail, receiverView{Hits: 1, Peak: 1}, 100, 100)
	if phantom.OK() {
		t.Fatal("a row marked sent while the receiver only failed must fail")
	}
	healthy := outboxObservation{Window: time.Minute, Drained: 5 * time.Second, Samples: []outboxSnap{snap(100, 0, 0, 0), snap(0, 100, 0, 100)}}
	var drained ScenarioResult
	judgeOutbox(&drained, outboxMode{Name: "ok", Path: "/ok"}, 100, healthy, receiverView{Hits: 100, OK: 100, Peak: 2}, 100, 100)
	if !drained.OK() {
		t.Fatalf("got %v", drained.Failed())
	}
}

func TestAuthorityServesAVerifiableCertificate(t *testing.T) {
	ip := netip.MustParseAddr("10.20.30.40")
	a, err := writeAuthority(t.TempDir(), ip)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(a.Cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: a.Pool, DNSName: ip.String()}); err != nil {
		t.Fatalf("the receiver certificate must verify for its own address: %v", err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: a.Pool, DNSName: "10.20.30.41"}); err == nil {
		t.Fatal("the certificate must not verify for another address")
	}
	raw, err := os.ReadFile(a.CAFile)
	if err != nil || !strings.Contains(string(raw), "BEGIN CERTIFICATE") {
		t.Fatalf("the CA file must hold a PEM certificate: %v", err)
	}
	info, err := os.Stat(a.CAFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the CA file must be 0600: %v %v", info, err)
	}
}

func TestLoadRecordingOverrunsTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recording.json")
	if err := writeLoadRecording(path, 1<<20); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec struct{ Steps []fakeStep }
	if err := json.Unmarshal(raw, &rec); err != nil || len(rec.Steps) != 1 {
		t.Fatalf("got %v, %v", rec, err)
	}
	total := 0
	for _, o := range rec.Steps[0].Output {
		total += len(o.Data)
		if len(o.Data) > 64<<10 {
			t.Fatal("a chunk must stay under the 64 KiB the server accepts")
		}
	}
	if total < 2*(1<<20) {
		t.Fatalf("the output must be at least twice the limit so the cut-off is exercised, got %d", total)
	}
}
