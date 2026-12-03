package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	memoryRatioLimit  = 1.25
	latencyRatioLimit = 2.0
	cheapRefusalLimit = 0.5
)

type Check struct {
	Name   string
	OK     bool
	Detail string
}

type Metric struct {
	Name     string
	Unit     string
	Value    float64
	Limit    float64
	HasLimit bool
}

func (m Metric) Over() bool { return m.HasLimit && m.Value > m.Limit }

type ScenarioResult struct {
	Name    string
	Scale   string
	Seconds float64
	Checks  []Check
	Metrics []Metric
	Notes   []string
	Problem string
	Skipped bool
}

func (r *ScenarioResult) Check(name string, ok bool, format string, args ...any) {
	r.Checks = append(r.Checks, Check{Name: name, OK: ok, Detail: fmt.Sprintf(format, args...)})
}

func (r *ScenarioResult) Metric(name, unit string, value float64) {
	r.Metrics = append(r.Metrics, Metric{Name: name, Unit: unit, Value: value})
}

func (r *ScenarioResult) Limited(name, unit string, value, limit float64) {
	r.Metrics = append(r.Metrics, Metric{Name: name, Unit: unit, Value: value, Limit: limit, HasLimit: true})
}

func (r *ScenarioResult) Note(format string, args ...any) {
	r.Notes = append(r.Notes, fmt.Sprintf(format, args...))
}

func (r ScenarioResult) Failed() []Check {
	var out []Check
	for _, c := range r.Checks {
		if !c.OK {
			out = append(out, c)
		}
	}
	return out
}

func (r ScenarioResult) OK() bool { return r.Problem == "" && len(r.Failed()) == 0 }

type LoadReport struct {
	Date      string
	Scale     string
	Machine   string
	Scenarios []ScenarioResult
}

func (l LoadReport) Failures() []string {
	var out []string
	for _, s := range l.Scenarios {
		if s.Problem != "" {
			out = append(out, s.Name+": "+s.Problem)
		}
		for _, c := range s.Failed() {
			out = append(out, s.Name+": "+c.Name+": "+c.Detail)
		}
	}
	return out
}

func (l LoadReport) Write(path string) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o600)
}

func (l LoadReport) Table() string {
	var b strings.Builder
	fmt.Fprintf(&b, "load report %s, scale %s, %s\n", l.Date, l.Scale, l.Machine)
	for _, s := range l.Scenarios {
		status := "ok"
		switch {
		case s.Skipped:
			status = "skipped"
		case !s.OK():
			status = "FAILED"
		}
		fmt.Fprintf(&b, "\n== %s: %s (%.1fs)\n", s.Name, status, s.Seconds)
		if s.Problem != "" {
			fmt.Fprintf(&b, "   problem: %s\n", s.Problem)
		}
		for _, c := range s.Checks {
			mark := "pass"
			if !c.OK {
				mark = "FAIL"
			}
			fmt.Fprintf(&b, "   [%s] %s: %s\n", mark, c.Name, c.Detail)
		}
		for _, m := range s.Metrics {
			over := ""
			if m.Over() {
				over = fmt.Sprintf("   over the proposed limit %s (report only)", trimFloat(m.Limit))
			}
			fmt.Fprintf(&b, "   %-44s %12s %s%s\n", m.Name, trimFloat(m.Value), m.Unit, over)
		}
		for _, n := range s.Notes {
			fmt.Fprintf(&b, "   note: %s\n", n)
		}
	}
	return b.String()
}

func trimFloat(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" {
		return "0"
	}
	return s
}

type Latencies []time.Duration

func (l Latencies) Millis(p float64) float64 {
	if len(l) == 0 {
		return 0
	}
	sorted := slices.Clone(l)
	slices.Sort(sorted)
	i := min(int(p*float64(len(sorted))), len(sorted)-1)
	return float64(sorted[i].Microseconds()) / 1000
}

func Ratio(num, den float64) float64 {
	if den <= 0 {
		return 0
	}
	return num / den
}

func StatusCounts(statuses []int) map[int]int {
	out := map[int]int{}
	for _, s := range statuses {
		out[s]++
	}
	return out
}

func FormatCounts(counts map[int]int) string {
	keys := make([]int, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d x%d", k, counts[k]))
	}
	return strings.Join(parts, ", ")
}

func Unexpected(counts map[int]int, allowed ...int) []int {
	var out []int
	for status := range counts {
		if !slices.Contains(allowed, status) {
			out = append(out, status)
		}
	}
	slices.Sort(out)
	return out
}
