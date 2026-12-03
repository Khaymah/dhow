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
	ac  *automaton
	b64 *automaton
	gen uint64
}

type Masker struct {
	mu       sync.Mutex
	secrets  map[string]bool
	patterns map[string]bool
	encoded  map[string]bool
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
		plain, b64 := variantSets(secret)
		for _, v := range plain {
			m.patterns[string(v)] = true
		}
		for _, v := range b64 {
			m.encoded[string(v)] = true
		}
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
	m.current.Store(&compiled{ac: newAutomaton(patternList(m.patterns)), b64: newAutomaton(patternList(m.encoded)), gen: m.gen})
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
