package masking_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
)

func base64Forms(v []byte) map[string]string {
	return map[string]string{
		"standard":                 base64.StdEncoding.EncodeToString(v),
		"standard without padding": base64.RawStdEncoding.EncodeToString(v),
		"url":                      base64.URLEncoding.EncodeToString(v),
		"url without padding":      base64.RawURLEncoding.EncodeToString(v),
	}
}

func secretOfLength(n int) []byte {
	const alphabet = "Zq9+/=Xw8~kT3_-Lm2!"
	out := make([]byte, n)
	for i := range out {
		out[i] = alphabet[(i*7+i/3)%len(alphabet)]
	}
	return out
}

func TestEveryBase64FormOfASecretIsMaskedWhateverTheChunking(t *testing.T) {
	lengths := []int{masking.MinLength, 5, 6, 7, 8, 16, 31, 100, 1000, masking.LongSecret}
	chunks := []int{1, 2, 3, 5, 8, 64, 1 << 20}
	for _, n := range lengths {
		value := secretOfLength(n)
		m := masking.New()
		require.True(t, m.Add(value))
		for name, form := range base64Forms(value) {
			for _, chunk := range chunks {
				t.Run(fmt.Sprintf("%d bytes %s chunk %d", n, name, chunk), func(t *testing.T) {
					input := "head " + form + " tail\n"
					s := m.Stream()
					var out strings.Builder
					for i := 0; i < len(input); i += chunk {
						out.Write(mustWrite(t, s, []byte(input[i:min(i+chunk, len(input))])))
					}
					out.Write(s.Close())
					assert.Equal(t, "head "+masking.Replacement+" tail\n", out.String())
				})
			}
		}
	}
}

func TestBase64OfTwoSecretsNextToEachOtherIsMasked(t *testing.T) {
	first, second := []byte("first-secret-value"), []byte("second/secret+value")
	m := masking.New()
	m.AddAll([][]byte{first, second})
	forms := base64Forms(first)
	other := base64Forms(second)
	for name, a := range forms {
		out := m.MaskString(a + " " + other[name])
		assert.Equal(t, masking.Replacement+" "+masking.Replacement, out, name)
	}
}

func TestBase64OfASecretShorterThanTheMinimumIsNotMasked(t *testing.T) {
	m := masking.New()
	assert.False(t, m.Add([]byte("abc")))
	encoded := base64.StdEncoding.EncodeToString([]byte("abc"))
	assert.Equal(t, encoded, m.MaskString(encoded))
}

func TestBase64MaskingKeepsUnrelatedBase64Text(t *testing.T) {
	m := masking.New()
	m.Add([]byte("a-registered-secret"))
	unrelated := base64.StdEncoding.EncodeToString([]byte("nothing to hide in this line of output"))
	assert.Equal(t, unrelated, m.MaskString(unrelated))
}
