package masking

import (
	"sync"
	"sync/atomic"
)

const (
	MinLength   = 4
	Replacement = "***"
	LongSecret  = 4 << 10
)

type compiled struct {
	ac        *automaton
	b64       *automaton
	longPlain *chunkSet
	longB64   *chunkSet
	gen       uint64
}

func (c *compiled) idle() bool {
	return c.ac.empty() && c.b64.empty() && c.longPlain == nil && c.longB64 == nil
}

type Masker struct {
	mu       sync.Mutex
	secrets  map[string]bool
	patterns map[string]bool
	encoded  map[string]bool
	plainLng []uint64
	b64Lng   []uint64
	gen      uint64
	current  atomic.Pointer[compiled]
}

func New() *Masker {
	m := &Masker{secrets: map[string]bool{}, patterns: map[string]bool{}, encoded: map[string]bool{}}
	m.current.Store(&compiled{ac: newAutomaton(nil), b64: newAutomaton(nil)})
	return m
}

func (m *Masker) Add(secret []byte) bool { return m.AddAll([][]byte{secret})[0] }

func (m *Masker) AddAll(secrets [][]byte) []bool {
	added := make([]bool, len(secrets))
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := false
	for i, secret := range secrets {
		if len(secret) < MinLength {
			continue
		}
		added[i] = true
		if m.secrets[string(secret)] {
			continue
		}
		m.secrets[string(secret)] = true
		set := variantSets(secret)
		for _, v := range set.plain {
			m.patterns[string(v)] = true
		}
		for _, v := range set.b64 {
			m.encoded[string(v)] = true
		}
		m.plainLng = append(m.plainLng, chunkHashes(set.longPlain)...)
		m.b64Lng = append(m.b64Lng, chunkHashes(set.longB64)...)
		changed = true
	}
	if changed {
		m.rebuild()
	}
	return added
}

func (m *Masker) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.secrets = map[string]bool{}
	m.patterns = map[string]bool{}
	m.encoded = map[string]bool{}
	m.plainLng, m.b64Lng = nil, nil
	m.rebuild()
}

func patternList(set map[string]bool) [][]byte {
	patterns := make([][]byte, 0, len(set))
	for p := range set {
		patterns = append(patterns, []byte(p))
	}
	return patterns
}

func (m *Masker) rebuild() {
	m.gen++
	m.current.Store(&compiled{
		ac: newAutomaton(patternList(m.patterns)), b64: newAutomaton(patternList(m.encoded)),
		longPlain: newChunkSet(m.plainLng), longB64: newChunkSet(m.b64Lng), gen: m.gen,
	})
}

func (m *Masker) Mask(b []byte) []byte {
	s := m.Stream()
	out := s.Write(b)
	return append(out, s.Flush()...)
}

func (m *Masker) MaskString(v string) string { return string(m.Mask([]byte(v))) }

func (m *Masker) MaxPatternLength() int {
	c := m.current.Load()
	return max(c.ac.maxLen, c.b64.maxLen)
}

func (m *Masker) Stream() *Stream {
	return &Stream{m: m, c: m.current.Load()}
}
