package masking_test

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
)

const longSize = 32 << 10

func longSecret(label string) []byte { return fakeSecret(label, longSize) }

func TestALongSecretIsMaskedInEveryEncodedForm(t *testing.T) {
	value := longSecret("long forms")
	m := masking.New()
	require.True(t, m.Add(value))
	forms := map[string]string{
		"raw":        string(value),
		"base64":     base64.StdEncoding.EncodeToString(value),
		"base64 raw": base64.RawStdEncoding.EncodeToString(value),
		"base64 url": base64.URLEncoding.EncodeToString(value),
		"hex":        hex.EncodeToString(value),
		"HEX":        strings.ToUpper(hex.EncodeToString(value)),
		"query":      url.QueryEscape(string(value)),
		"path":       url.PathEscape(string(value)),
	}
	for name, form := range forms {
		out := m.MaskString("before " + form + " after\n")
		assert.Equal(t, "before *** after\n", out, name)
	}
}

func TestALongSecretIsMaskedAsWrappedBase64AtEveryShift(t *testing.T) {
	value := longSecret("long wrapped")
	m := masking.New()
	require.True(t, m.Add(value))
	for _, prefix := range []int{0, 1, 2, 5} {
		for _, width := range []int{64, 76} {
			encoded := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("u", prefix) + string(value)))
			data := "head\n" + wrapAt(encoded, width, "\r\n") + "tail\n"
			region := secretRegion(encoded, prefix, len(value))
			for _, cut := range []int{0, 1, 31, 32, 33, 1000, len(data) / 2, len(data) - 33, len(data) - 1, len(data)} {
				out := streamedAt(t, m, data, cut)
				window, found := leaks(out, region)
				require.False(t, found, "prefix %d width %d cut %d: %q survived", prefix, width, cut, window)
				require.True(t, strings.HasPrefix(out, "head\n") && strings.HasSuffix(out, "tail\n"))
			}
		}
	}
}

func TestALongSecretPrintedInPartIsMaskedExceptItsEdges(t *testing.T) {
	value := longSecret("long part")
	m := masking.New()
	require.True(t, m.Add(value))
	encoded := hex.EncodeToString(value)
	out := m.MaskString("x" + encoded[100:5000] + "y")
	assert.True(t, strings.HasPrefix(out, "x"))
	assert.True(t, strings.HasSuffix(out, "y"))
	assert.Contains(t, out, masking.Replacement)
	assert.Less(t, len(out), 2+2*64+len(masking.Replacement)+1)
}

func TestLongSecretsDoNotMaskUnrelatedText(t *testing.T) {
	m := masking.New()
	require.True(t, m.Add(longSecret("long clean")))
	text := strings.Repeat("2026-01-02 build step finished in 12.4s, 3 warnings\n", 200)
	assert.Equal(t, text, m.MaskString(text))
}

func TestFiftyServerMaximumSecretsStayCheap(t *testing.T) {
	batch := make([][]byte, 50)
	for i := range batch {
		batch[i] = longSecret(fmt.Sprint("fifty ", i))
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	m := masking.New()
	added := m.AddAll(batch)
	took := time.Since(start)
	runtime.GC()
	runtime.ReadMemStats(&after)
	live := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("built in %s, %d MiB live", took, live>>20)
	assert.Less(t, took, 60*time.Second)
	assert.Less(t, live, int64(192<<20))
	for _, a := range added {
		assert.True(t, a)
	}
	assert.Equal(t, "***", m.MaskString(hex.EncodeToString(batch[49])))
	runtime.KeepAlive(m)
}

func TestALongSecretIsFoundByTheFinder(t *testing.T) {
	value := longSecret("long finder")
	m := masking.New()
	require.True(t, m.Add(value))
	f := m.Finder()
	assert.True(t, f.Found([]byte(hex.EncodeToString(value))))
	f.Reset()
	assert.True(t, f.Found([]byte(base64.StdEncoding.EncodeToString([]byte("ab"+string(value))))))
	f.Reset()
	assert.False(t, f.Found([]byte(strings.Repeat("nothing to see here\n", 100))))
}
