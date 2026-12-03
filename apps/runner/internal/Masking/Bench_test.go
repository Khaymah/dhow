package masking_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	masking "github.com/Khaymah/dhow/apps/runner/internal/Masking"
)

const benchChunk = 4 << 10

func benchSecrets(count, size int) [][]byte {
	out := make([][]byte, count)
	for i := range out {
		b := make([]byte, size)
		_, _ = rand.Read(b)
		out[i] = []byte(base64.RawStdEncoding.EncodeToString(b)[:size])
	}
	return out
}

func benchLog(withSecret []byte) []byte {
	var b strings.Builder
	for b.Len() < benchChunk {
		b.WriteString("2026-01-02T03:04:05Z step build: compiling package internal/example ok 12.4s\n")
		if withSecret != nil && b.Len() > benchChunk/2 {
			b.WriteString("token " + string(withSecret) + "\n")
			withSecret = nil
		}
	}
	return []byte(b.String())
}

func BenchmarkStreamCleanShortSecrets(b *testing.B) {
	m := masking.New()
	m.AddAll(benchSecrets(5, 24))
	data := benchLog(nil)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for range b.N {
		s := m.Stream()
		_, _ = s.Write(data)
		_ = s.Close()
	}
}

func BenchmarkStreamHitShortSecrets(b *testing.B) {
	secrets := benchSecrets(5, 24)
	m := masking.New()
	m.AddAll(secrets)
	data := benchLog(secrets[2])
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for range b.N {
		s := m.Stream()
		_, _ = s.Write(data)
		_ = s.Close()
	}
}

func BenchmarkBuildShortSecrets(b *testing.B) {
	secrets := benchSecrets(50, 64)
	b.ReportAllocs()
	for range b.N {
		masking.New().AddAll(secrets)
	}
}

func BenchmarkBuildLongSecrets(b *testing.B) {
	for _, size := range []int{4 << 10, 32 << 10} {
		secrets := benchSecrets(50, size)
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				masking.New().AddAll(secrets)
			}
		})
	}
}

func BenchmarkStreamCleanLongSecrets(b *testing.B) {
	m := masking.New()
	m.AddAll(benchSecrets(50, 32<<10))
	data := benchLog(nil)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for range b.N {
		s := m.Stream()
		_, _ = s.Write(data)
		_ = s.Close()
	}
}
