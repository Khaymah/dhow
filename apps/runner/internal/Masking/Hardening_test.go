package masking_test

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
)

const (
	runWrite    = 64 << 10
	runTotal    = 8 << 20
	longTotal   = 2 << 20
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

func pumpRuns(t *testing.T, m *masking.Masker, lead, unit string, total, write int) (int, int, time.Duration) {
	s := m.Stream()
	start := time.Now()
	emitted := len(mustWrite(t, s, []byte(lead)))
	block := []byte(strings.Repeat(unit, write/len(unit)))
	sent := 0
	for ; sent < total; sent += len(block) {
		emitted += len(mustWrite(t, s, block))
		if s.Pending() > m.HeldBound() {
			t.Fatalf("held %d bytes after %d, over the bound %d", s.Pending(), sent, m.HeldBound())
		}
	}
	emitted += len(s.Close())
	return emitted, sent, time.Since(start)
}

func TestRunsOfLineBreaksAreEmittedAndNeverHeld(t *testing.T) {
	for name, m := range map[string]*masking.Masker{"short": shortMasker(t), "long": longMasker(t)} {
		write := runWrite
		if name == "long" {
			write = longRunSize
		}
		for _, c := range []struct{ lead, unit string }{
			{"", "\n"}, {"", "\r\n"}, {"Q", "\n"}, {"Q", "\r\n"}, {"Q", " "}, {"QWJj", "\t"}, {"QWJjZGVm", " \n"}, {"Q", "\n" + strings.Repeat(" ", 200)}, {"Q", "\r\n" + strings.Repeat("\t", 200)},
		} {
			emitted, sent, _ := pumpRuns(t, m, c.lead, c.unit, longTotal/4, write)
			assert.Equal(t, len(c.lead)+sent, emitted, "%s %q %q", name, c.lead, c.unit)
		}
	}
}

func bestOf(t *testing.T, m *masking.Masker, unit string, total, write int) time.Duration {
	best := time.Hour
	for range 2 {
		_, _, took := pumpRuns(t, m, "Q", unit, total, write)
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
		for _, unit := range []string{"\n", "\r\n", " ", "\n" + strings.Repeat(" ", 200)} {
			half, full := bestOf(t, m, unit, total/2, write), bestOf(t, m, unit, total, write)
			t.Logf("%s %q: half %s, full %s", name, unit[:min(len(unit), 2)], half, full)
			assert.Less(t, full, 3*half+50*time.Millisecond, name)
		}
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

func TestAMatchEndsAfterSeventeenLineBreakBytesOrTooManyBlanks(t *testing.T) {
	m := shortMasker(t)
	encoded := base64.StdEncoding.EncodeToString([]byte("Abcdefghij"))
	for _, sep := range []string{strings.Repeat("\n", 17), strings.Repeat("\r\n", 8) + "\r", strings.Repeat(" ", 257), "\n" + strings.Repeat("\t", 257)} {
		far := encoded[:8] + sep + encoded[8:]
		assert.Equal(t, far, m.MaskString(far), "%q", sep[:min(len(sep), 6)])
	}
	for _, sep := range []string{strings.Repeat("\n", 16), strings.Repeat("\r\n", 8), strings.Repeat(" ", 256), "\n" + strings.Repeat("\t", 255)} {
		assert.NotContains(t, m.MaskString(encoded[:8]+sep+encoded[8:]), "Z2hpag", "%q", sep[:min(len(sep), 6)])
	}
}

func TestIndentedWrappedBlocksAreMasked(t *testing.T) {
	for _, size := range []int{10, 300} {
		secretValue := fakeSecret("indent", size)
		m := masking.New()
		require.True(t, m.Add(secretValue))
		encoded := base64.StdEncoding.EncodeToString(secretValue)
		region := secretRegion(encoded, 0, size)
		for _, indent := range []int{15, 16, 20, 24, 64, 256} {
			for _, blank := range []string{" ", "\t"} {
				for _, eol := range []string{"\n", "\r\n"} {
					sep := eol + strings.Repeat(blank, indent)
					data := "head" + sep + wrapAt(encoded, 64, sep) + "tail"
					for _, cut := range []int{0, len(data) / 2, len(data)} {
						out := streamedAt(t, m, data, cut)
						window, found := leaks(out, region)
						require.False(t, found, "size %d indent %d %q %q: %q survived", size, indent, blank, eol, window)
					}
				}
			}
		}
	}
}

func TestWrappedHexLikeXxdIsMasked(t *testing.T) {
	for _, size := range []int{10, 5000} {
		secretValue := fakeSecret("hex wrap", size)
		m := masking.New()
		require.True(t, m.Add(secretValue))
		lead := strings.Repeat("u", 25)
		for _, form := range []func(string) string{strings.ToLower, strings.ToUpper} {
			encoded := form(hex.EncodeToString([]byte(lead + string(secretValue))))
			region := encoded[50:]
			data := wrapAt(encoded, 60, "\n")
			for _, cut := range []int{0, 61, len(data) / 2, len(data)} {
				out := streamedAt(t, m, data, cut)
				window, found := leaks(out, region)
				require.False(t, found, "size %d cut %d: %q survived", size, cut, window)
			}
		}
	}
}

func TestWritingToAClosedStreamFailsWithTheSentinel(t *testing.T) {
	s := shortMasker(t).Stream()
	_ = s.Close()
	_, err := s.Write([]byte("more"))
	require.ErrorIs(t, err, masking.ErrStreamClosed)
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
	assert.Equal(t, "x ", string(mustWrite(t, s, []byte("x tops"))))
	assert.Equal(t, "tops", string(s.Close()))
	out, err := s.Write([]byte("ecret"))
	assert.ErrorIs(t, err, masking.ErrStreamClosed)
	assert.Empty(t, out)
	assert.Empty(t, s.Close())
}

func spreadSecret() (secretValue []byte, input string) {
	secretValue = fakeSecret("spread", 1000)
	var b strings.Builder
	b.WriteString("start ")
	for _, c := range base64.StdEncoding.EncodeToString(secretValue) {
		b.WriteRune(c)
		b.WriteString(strings.Repeat(" ", 256))
	}
	return secretValue, b.String()
}

func chunked(t *testing.T, m *masking.Masker, data string, size int) string {
	s := m.Stream()
	var out strings.Builder
	for i := 0; i < len(data); i += size {
		out.Write(mustWrite(t, s, []byte(data[i:min(i+size, len(data))])))
	}
	out.Write(s.Close())
	return out.String()
}

func TestTheHeldCapGivesTheSameOutputForEveryChunking(t *testing.T) {
	secretValue, input := spreadSecret()
	require.Greater(t, len(input), masking.MaxHeldBytes)
	m := masking.New()
	require.True(t, m.Add(secretValue))
	want := m.MaskString(input)
	assert.Contains(t, want, masking.Replacement)
	flat := strings.ReplaceAll(want, " ", "")
	encoded := base64.StdEncoding.EncodeToString(secretValue)
	assert.NotContains(t, flat, encoded[:12])
	assert.NotContains(t, flat, encoded[400:412])
	for _, size := range []int{1, 7, 4096, 65536, len(input)} {
		assert.Equal(t, want, chunked(t, m, input, size), "chunk %d", size)
	}
	assert.True(t, m.Finder().Found([]byte(input)))
}

func TestAfterTheCapTheNextEncodedSecretIsMaskedNormally(t *testing.T) {
	secretValue, input := spreadSecret()
	m := masking.New()
	require.True(t, m.Add(secretValue))
	require.True(t, m.Add([]byte("Abcdefghij")))
	out := m.MaskString(input + " " + base64.StdEncoding.EncodeToString([]byte("Abcdefghij")))
	assert.True(t, strings.HasSuffix(out, " ***"), out[len(out)-20:])
}

func TestAReducedCapGivesTheSameOutputForEveryChunking(t *testing.T) {
	secretValue := fakeSecret("reduced", 200)
	m := masking.New()
	require.True(t, m.Add(secretValue))
	m.SetHeldCap(512)
	var b strings.Builder
	for _, c := range base64.StdEncoding.EncodeToString(secretValue) {
		b.WriteRune(c)
		b.WriteString(strings.Repeat(" ", 7))
	}
	input := "x " + b.String() + " y"
	want := m.MaskString(input)
	for _, size := range []int{1, 3, 7, 64, len(input)} {
		assert.Equal(t, want, chunked(t, m, input, size), "chunk %d", size)
	}
	s := m.Stream()
	for i := 0; i < len(input); i++ {
		mustWrite(t, s, []byte{input[i]})
		require.LessOrEqual(t, s.Pending(), m.HeldBound())
	}
}
