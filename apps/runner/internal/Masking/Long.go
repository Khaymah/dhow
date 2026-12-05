package masking

import (
	"crypto/rand"
	"encoding/binary"
	"math/bits"
	"slices"
)

const (
	longWindow        = 32
	mixMultiplier     = uint64(0xff51afd7ed558ccd)
	mixShift          = 33
	bloomBitsPerEntry = 16
	minBloomBits      = 64
	wordBits          = 64
)

type hashKey struct {
	mult uint64
	lead uint64
	seed uint64
}

func newHashKey() *hashKey {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	k := &hashKey{mult: binary.LittleEndian.Uint64(raw[:8]) | 1, seed: binary.LittleEndian.Uint64(raw[8:])}
	k.lead = 1
	for range longWindow - 1 {
		k.lead *= k.mult
	}
	return k
}

func (k *hashKey) final(h uint64) uint64 {
	h ^= k.seed
	h ^= h >> mixShift
	h *= mixMultiplier
	h ^= h >> mixShift
	return h
}

func (k *hashKey) window(w []byte) uint64 {
	var h uint64
	for _, b := range w {
		h = h*k.mult + uint64(b)
	}
	return h
}

func (k *hashKey) chunks(dst []uint64, f []byte) []uint64 {
	if len(f) < longWindow {
		return dst
	}
	dst = slices.Grow(dst, len(f)/longWindow+1)
	for i := 0; i+longWindow <= len(f); i += longWindow {
		dst = append(dst, k.final(k.window(f[i:i+longWindow])))
	}
	if len(f)%longWindow != 0 {
		dst = append(dst, k.final(k.window(f[len(f)-longWindow:])))
	}
	return dst
}

type hashSink struct {
	key   *hashKey
	plain []uint64
	fold  []uint64
}

func (h *hashSink) addPlain(v []byte) { h.plain = h.key.chunks(h.plain, v) }

func (h *hashSink) addBase64(v []byte) { h.fold = h.key.chunks(h.fold, v) }

func stripSkippable(v []byte) []byte {
	out := make([]byte, 0, len(v))
	for _, b := range v {
		if !isSkip(b) {
			out = append(out, b)
		}
	}
	return out
}

func longHashes(secret []byte, key *hashKey) (plain, fold []uint64) {
	sink := &hashSink{key: key}
	encodings(secret, sink)
	sink.addBase64(stripSkippable(secret))
	return sink.plain, sink.fold
}

type chunkSet struct {
	hashes []uint64
	bloom  []uint64
	shift  uint
}

func newChunkSet(hashes []uint64) *chunkSet {
	if len(hashes) == 0 {
		return nil
	}
	sorted := slices.Clone(hashes)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	size := max(minBloomBits, 1<<bits.Len(uint(len(sorted)*bloomBitsPerEntry-1)))
	set := &chunkSet{hashes: sorted, bloom: make([]uint64, size/wordBits), shift: uint(wordBits - bits.TrailingZeros(uint(size)))}
	for _, h := range sorted {
		idx := h >> set.shift
		set.bloom[idx/wordBits] |= 1 << (idx % wordBits)
	}
	return set
}

func (c *chunkSet) has(h uint64, key *hashKey) bool {
	h = key.final(h)
	idx := h >> c.shift
	if c.bloom[idx/wordBits]&(1<<(idx%wordBits)) == 0 {
		return false
	}
	_, ok := slices.BinarySearch(c.hashes, h)
	return ok
}

type roller struct {
	buf  [longWindow]byte
	head int
	n    int
	h    uint64
}

func (r *roller) reset() { *r = roller{} }

func (r *roller) push(b byte, k *hashKey) bool {
	if r.n < longWindow {
		r.buf[r.n] = b
		r.n++
		r.h = r.h*k.mult + uint64(b)
		return r.n == longWindow
	}
	out := r.buf[r.head]
	r.buf[r.head] = b
	r.head = (r.head + 1) % longWindow
	r.h = (r.h-uint64(out)*k.lead)*k.mult + uint64(b)
	return true
}
