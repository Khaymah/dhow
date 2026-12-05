package masking_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
)

const windowBytes = 12

func fakeSecret(label string, n int) []byte {
	var b strings.Builder
	h := sha256.Sum256([]byte(label))
	for b.Len() < n {
		b.WriteString(base64.RawStdEncoding.EncodeToString(h[:]))
		h = sha256.Sum256(h[:])
	}
	return []byte(b.String()[:n])
}

func wrapAt(encoded string, width int, eol string) string {
	var b strings.Builder
	for i := 0; i < len(encoded); i += width {
		b.WriteString(encoded[i:min(i+width, len(encoded))])
		b.WriteString(eol)
	}
	return b.String()
}

func secretRegion(encoded string, prefixLen, secretLen int) string {
	start := (prefixLen*8 + 5) / 6
	end := (prefixLen + secretLen) * 8 / 6
	return encoded[start:min(end, len(encoded))]
}

func leaks(out, region string) (string, bool) {
	flat := strings.NewReplacer("\r", "", "\n", "", " ", "", "\t", "").Replace(out)
	for i := 0; i+windowBytes <= len(region); i++ {
		if strings.Contains(flat, region[i:i+windowBytes]) {
			return region[i : i+windowBytes], true
		}
	}
	return "", false
}

func mustWrite(t testing.TB, s *masking.Stream, p []byte) []byte {
	t.Helper()
	out, err := s.Write(p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func streamedAt(t testing.TB, m *masking.Masker, data string, cut int) string {
	s := m.Stream()
	return string(mustWrite(t, s, []byte(data[:cut]))) + string(mustWrite(t, s, []byte(data[cut:]))) + string(s.Close())
}

type wrapCase struct {
	alphabet string
	enc      *base64.Encoding
	prefix   int
	width    int
	eol      string
	size     int
}

func (c wrapCase) String() string {
	return fmt.Sprintf("%s prefix %d width %d eol %q size %d", c.alphabet, c.prefix, c.width, c.eol, c.size)
}

func wrapCases() []wrapCase {
	var out []wrapCase
	alphabets := map[string]*base64.Encoding{"std": base64.StdEncoding, "url": base64.URLEncoding}
	for name, enc := range alphabets {
		for _, prefix := range []int{0, 1, 2, 5} {
			for _, width := range []int{64, 76} {
				for _, eol := range []string{"\n", "\r\n", " \n", "\n  ", "\n\t", "\n\n", "\r\n\r\n", " \r\n    ", "\n\n\n\n\n", "\r\n\r\n\r\n", "\r\n\r\n\r\n    "} {
					for _, size := range []int{10, 47, 49, 57, 59, 120, 400} {
						out = append(out, wrapCase{name, enc, prefix, width, eol, size})
					}
				}
			}
		}
	}
	return out
}

func TestWrappedBase64IsMaskedOnEveryLineAtEveryShiftWidthAndSplit(t *testing.T) {
	for _, c := range wrapCases() {
		secretValue := fakeSecret(c.String(), c.size)
		m := masking.New()
		require.True(t, m.Add(secretValue), c)
		prefix := strings.Repeat("u", c.prefix)
		encoded := c.enc.EncodeToString([]byte(prefix + string(secretValue)))
		region := secretRegion(encoded, c.prefix, c.size)
		data := "head\n" + wrapAt(encoded, c.width, c.eol) + "tail\n"
		for cut := 0; cut <= len(data); cut++ {
			out := streamedAt(t, m, data, cut)
			if window, found := leaks(out, region); found {
				t.Fatalf("%s cut %d: window %q survived in %q", c, cut, window, out)
			}
			require.Equal(t, strings.Count(data, "\n"), strings.Count(out, "\n"), "%s cut %d: %q", c, cut, out)
			require.True(t, strings.HasPrefix(out, "head\n") && strings.HasSuffix(out, "tail\n"), "%s cut %d: %q", c, cut, out)
		}
	}
}

func TestWrappedBase64WithoutPaddingIsMasked(t *testing.T) {
	secretValue := fakeSecret("unpadded", 200)
	m := masking.New()
	require.True(t, m.Add(secretValue))
	for _, prefix := range []int{0, 1, 2} {
		encoded := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("u", prefix) + string(secretValue)))
		out := m.MaskString(wrapAt(encoded, 76, "\n"))
		_, found := leaks(out, secretRegion(encoded, prefix, len(secretValue)))
		assert.False(t, found, "prefix %d: %q", prefix, out)
	}
}

func TestRawValuesAreNotMatchedAcrossLineBreaks(t *testing.T) {
	m := masking.New()
	require.True(t, m.Add([]byte("topsecret")))
	assert.Equal(t, "top\nsecret", m.MaskString("top\nsecret"))
}

func TestMatchingContinuesAcrossLineBreaksOfEncodedFormsOnly(t *testing.T) {
	secretValue := fakeSecret("breaks", 40)
	m := masking.New()
	require.True(t, m.Add(secretValue))
	encoded := base64.StdEncoding.EncodeToString(secretValue)
	broken := encoded[:20] + "\r\n" + encoded[20:]
	assert.Equal(t, "***\r\n***\n", m.MaskString(broken+"\n"))
}
