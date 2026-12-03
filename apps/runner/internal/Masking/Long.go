package masking

import (
	"math/bits"
	"slices"
)

const (
	longWindow        = 32
	longMultiplier    = uint64(0x9e3779b97f4a7c15)
	bloomBitsPerEntry = 16
	minBloomBits      = 64
	wordBits          = 64
)

var longLead = leadPower()

func leadPower() uint64 {
	p := uint64(1)
	for range longWindow - 1 {
		p *= longMultiplier
	}
	return p
}

func hashWindow(w []byte) uint64 {
	var h uint64
	for _, b := range w {
		h = h*longMultiplier + uint64(b)
	}
	return h
}

func chunkHashes(forms [][]byte) []uint64 {
	var out []uint64
	for _, f := range forms {
		if len(f) < longWindow {
			continue
		}
		for i := 0; i+longWindow <= len(f); i += longWindow {
			out = append(out, hashWindow(f[i:i+longWindow]))
		}
		if len(f)%longWindow != 0 {
			out = append(out, hashWindow(f[len(f)-longWindow:]))
		}
	}
	return out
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

func (c *chunkSet) has(h uint64) bool {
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

func (r *roller) push(b byte) bool {
	if r.n < longWindow {
		r.buf[r.n] = b
		r.n++
		r.h = r.h*longMultiplier + uint64(b)
		return r.n == longWindow
	}
	out := r.buf[r.head]
	r.buf[r.head] = b
	r.head = (r.head + 1) % longWindow
	r.h = (r.h-uint64(out)*longLead)*longMultiplier + uint64(b)
	return true
}
