package main

import (
	"strings"
	"testing"
	"time"
)

func TestLatenciesMillis(t *testing.T) {
	var hundred Latencies
	for i := 1; i <= 100; i++ {
		hundred = append(hundred, time.Duration(i)*time.Millisecond)
	}
	tests := []struct {
		name string
		in   Latencies
		p    float64
		want float64
	}{
		{"p50", hundred, 0.50, 51},
		{"p99", hundred, 0.99, 100},
		{"p100 clamps", hundred, 1.0, 100},
		{"empty", nil, 0.99, 0},
		{"unsorted input", Latencies{3 * time.Millisecond, time.Millisecond, 2 * time.Millisecond}, 0.5, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.in.Millis(tc.p); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRatio(t *testing.T) {
	if Ratio(5, 0) != 0 || Ratio(5, -1) != 0 {
		t.Fatal("a zero or negative denominator must give 0")
	}
	if Ratio(5, 2) != 2.5 {
		t.Fatal("5 over 2 must be 2.5")
	}
}

func TestUnexpected(t *testing.T) {
	counts := StatusCounts([]int{200, 200, 429, 503, 500, 502})
	got := Unexpected(counts, 200, 429, 503)
	if len(got) != 2 || got[0] != 500 || got[1] != 502 {
		t.Fatalf("got %v, want [500 502]", got)
	}
	if got := Unexpected(StatusCounts(nil), 200); len(got) != 0 {
		t.Fatalf("got %v, want none", got)
	}
	if FormatCounts(counts) != "200 x2, 429 x1, 500 x1, 502 x1, 503 x1" {
		t.Fatalf("unexpected format %q", FormatCounts(counts))
	}
}

func TestOnlyChecksFail(t *testing.T) {
	slow := ScenarioResult{Name: "slow"}
	slow.Limited("p99 ratio", "x", 9, latencyRatioLimit)
	slow.Check("no 5xx", true, "none")
	if !slow.OK() {
		t.Fatal("a metric over its proposed limit must not fail the scenario")
	}
	if !slow.Metrics[0].Over() {
		t.Fatal("the metric must still be marked over its limit")
	}
	wrong := ScenarioResult{Name: "wrong"}
	wrong.Check("status", false, "got 500")
	if wrong.OK() {
		t.Fatal("a failed check must fail the scenario")
	}
	crashed := ScenarioResult{Name: "crashed", Problem: "the server exited"}
	rep := LoadReport{Scenarios: []ScenarioResult{slow, wrong, crashed}}
	failures := rep.Failures()
	if len(failures) != 2 || !strings.HasPrefix(failures[0], "wrong:") || !strings.HasPrefix(failures[1], "crashed:") {
		t.Fatalf("got %v", failures)
	}
	table := rep.Table()
	if !strings.Contains(table, "over the proposed limit 2 (report only)") || !strings.Contains(table, "FAILED") {
		t.Fatalf("the table must show both marks:\n%s", table)
	}
}
