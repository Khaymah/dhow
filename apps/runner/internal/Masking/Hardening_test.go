package masking_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
)

const (
	runWrite    = 64 << 10
	runTotal    = 16 << 20
	longTotal   = 4 << 20
	longRunSize = 4096
)

func shortMasker(t *testing.T) *masking.Masker {
	m := masking.New()
	require.True(t, m.Add([]byte("Abcdefghij")))
	return m
}

func longMasker(t *testing.T) *masking.Masker {
	m := masking.New()
	batch := make([][]byte, 50)
	for i := range batch {
		batch[i] = longSecret(strings.Repeat("run ", i+1))
	}
	m.AddAll(batch)
	require.True(t, m.Add([]byte("Abcdefghij")))
	return m
}

func pumpRuns(t *testing.T, m *masking.Masker, lead, unit string, total, write int) (int, time.Duration) {
	s := m.Stream()
	start := time.Now()
	emitted := len(s.Write([]byte(lead)))
	block := []byte(strings.Repeat(unit, write/len(unit)))
	for sent := 0; sent < total; sent += len(block) {
		emitted += len(s.Write(block))
		if s.Pending() > m.HeldBound() {
			t.Fatalf("held %d bytes after %d, over the bound %d", s.Pending(), sent, m.HeldBound())
		}
	}
	emitted += len(s.Close())
	return emitted, time.Since(start)
}

func TestRunsOfLineBreaksAreEmittedAndNeverHeld(t *testing.T) {
	for name, m := range map[string]*masking.Masker{"short": shortMasker(t), "long": longMasker(t)} {
		write := runWrite
		if name == "long" {
			write = longRunSize
		}
		for _, c := range []struct{ lead, unit string }{
			{"", "\n"}, {"", "\r\n"}, {"Q", "\n"}, {"Q", "\r\n"}, {"Q", " "}, {"QWJj", "\t"}, {"QWJjZGVm", " \n"},
		} {
			emitted, _ := pumpRuns(t, m, c.lead, c.unit, longTotal/4, write)
			assert.Equal(t, len(c.lead)+(longTotal/4/write*(write/len(c.unit)))*len(c.unit), emitted, "%s %q %q", name, c.lead, c.unit)
		}
	}
}

func bestOf(t *testing.T, m *masking.Masker, total, write int) time.Duration {
	best := time.Hour
	for range 3 {
		_, took := pumpRuns(t, m, "Q", "\n", total, write)
		best = min(best, took)
	}
	return best
}

func TestRunsOfLineBreaksCostLinearTime(t *testing.T) {
	for name, m := range map[string]*masking.Masker{"short": shortMasker(t), "long": longMasker(t)} {
		write, total := runWrite, runTotal
		if name == "long" {
			write, total = longRunSize, longTotal
		}
		half, full := bestOf(t, m, total/2, write), bestOf(t, m, total, write)
		t.Logf("%s: half %s, full %s", name, half, full)
		assert.Less(t, full, 3*half+50*time.Millisecond, name)
	}
}

func TestBlankLinesAndIndentInsideAWrappedBlockAreMasked(t *testing.T) {
	m := shortMasker(t)
	encoded := base64.StdEncoding.EncodeToString([]byte("Abcdefghij"))
	for _, sep := range []string{" \n", "\n  ", "\n\n", "\r\n\r\n", "\n\t", " \r\n    ", "\n" + strings.Repeat(" ", 15)} {
		out := m.MaskString(encoded[:8] + sep + encoded[8:])
		assert.NotContains(t, out, "Z2hpag", sep)
		assert.NotContains(t, out, "QWJjZGVm", sep)
		assert.Equal(t, strings.Count(sep, "\n"), strings.Count(out, "\n"), sep)
	}
}

func TestAMatchDoesNotSpanMoreThanASmallRunOfSeparators(t *testing.T) {
	m := shortMasker(t)
	encoded := base64.StdEncoding.EncodeToString([]byte("Abcdefghij"))
	far := encoded[:8] + strings.Repeat("\n", 40) + encoded[8:]
	assert.Equal(t, far, m.MaskString(far))
}

func TestTheRawFormOfALongSecretIsMaskedWhenCutAnywhere(t *testing.T) {
	value := longSecret("raw cuts")[:5600]
	m := masking.New()
	require.True(t, m.Add(value))
	text := string(value)
	for cut := 0; cut <= len(text); cut += 1 + 6*min(cut/100, 1, (len(text)-cut)/100) {
		for _, part := range []string{text[:cut], text[cut:]} {
			out := m.MaskString(part)
			for i := 0; i+32 <= len(out); i++ {
				if strings.Contains(text, out[i:i+32]) {
					t.Fatalf("cut %d leaks a run of 32 in %q", cut, out)
				}
			}
		}
	}
}

func TestTheRawFormOfALongSecretIsMaskedWhenFolded(t *testing.T) {
	value := longSecret("raw folds")[:5600]
	m := masking.New()
	require.True(t, m.Add(value))
	for _, width := range []int{64, 76, 80} {
		out := m.MaskString(wrapAt(string(value), width, "\n"))
		flat := strings.ReplaceAll(out, "\n", "")
		for i := 0; i+32 <= len(flat); i++ {
			if strings.Contains(string(value), flat[i:i+32]) {
				t.Fatalf("width %d leaks a run of 32 in %q", width, out)
			}
		}
		assert.Contains(t, out, masking.Replacement)
	}
}

func TestOrdinaryTextIsNotChangedByTheSeparatorTolerance(t *testing.T) {
	m := masking.New()
	for _, secretValue := range []string{"abcd", "Abcdefghij", "hunter2!", "password", "s3cr3t-value"} {
		require.True(t, m.Add([]byte(secretValue)))
	}
	text := strings.Repeat("2026-01-02 12:00:03 INFO build step finished\n  in 12.4s with 3 warnings\n\tdone ok Q W J j\n\n", 400)
	assert.Equal(t, text, m.MaskString(text))
}

func TestACloseStreamIsTerminal(t *testing.T) {
	m := masking.New()
	require.True(t, m.Add([]byte("topsecret")))
	s := m.Stream()
	assert.Equal(t, "x ", string(s.Write([]byte("x tops"))))
	assert.Equal(t, "tops", string(s.Close()))
	assert.Empty(t, s.Write([]byte("ecret")))
	assert.Empty(t, s.Close())
}
