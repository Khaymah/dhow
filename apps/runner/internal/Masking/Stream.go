package masking

import "errors"

const (
	maxBreakRun      = 4
	maxBlankRun      = 256
	MaxHeldBytes     = 256 << 10
	compactThreshold = 1024
)

var ErrStreamClosed = errors.New("the masking stream is closed")

func isBreak(b byte) bool { return b == '\n' || b == '\r' }

func isSkip(b byte) bool { return isBreak(b) || b == ' ' || b == '\t' }

type Stream struct {
	m        *Masker
	c        *compiled
	state    int32
	b64State int32
	breaks   int
	blanks   int
	plainRun roller
	foldRun  roller
	pending  []byte
	covered  []bool
	marks    []int64
	head     int
	base     int64
	inMask   bool
	closed   bool
}

func (s *Stream) refresh() {
	latest := s.m.current.Load()
	if latest == s.c {
		return
	}
	s.c = latest
	s.resetState()
	old := s.pending
	oldCovered := s.covered
	s.pending, s.covered = s.pending[:0:0], s.covered[:0:0]
	s.marks, s.head, s.base = nil, 0, 0
	for i, b := range old {
		s.feed(b)
		if oldCovered[i] {
			s.covered[len(s.covered)-1] = true
		}
	}
}

func (s *Stream) feed(b byte) {
	s.pending = append(s.pending, b)
	s.covered = append(s.covered, false)
	s.scan(len(s.pending)-1, b)
}

func (s *Stream) resetState() {
	s.state, s.b64State, s.breaks, s.blanks = root, root, 0, 0
	s.plainRun.reset()
	s.foldRun.reset()
}

func (s *Stream) coverPlain(at, n int) {
	for i := max(at-n+1, 0); i <= at; i++ {
		s.covered[i] = true
	}
}

func (s *Stream) scan(at int, b byte) {
	ac := s.c.ac
	if s.state == root {
		s.state = ac.rootTo[b]
	} else {
		s.state = ac.step(s.state, b)
	}
	if s.state != root {
		if n := int(ac.out[s.state]); n > 0 {
			s.coverPlain(at, n)
		}
	}
	if s.c.longPlain != nil && s.plainRun.push(b, s.c.key) && s.c.longPlain.has(s.plainRun.h, s.c.key) {
		s.coverPlain(at, longWindow)
	}
	if isSkip(b) {
		if isBreak(b) {
			s.breaks++
		} else {
			s.blanks++
		}
		if s.breaks > maxBreakRun || s.blanks > maxBlankRun {
			s.endEncodedMatch()
		}
		return
	}
	s.breaks, s.blanks = 0, 0
	enc := s.c.b64
	if s.b64State == root {
		s.b64State = enc.rootTo[b]
	} else {
		s.b64State = enc.step(s.b64State, b)
	}
	if s.b64State == root && s.c.longFold == nil {
		s.marks, s.head = s.marks[:0], 0
		return
	}
	s.marks = append(s.marks, s.base+int64(at))
	if s.c.longFold != nil && s.foldRun.push(b, s.c.key) && s.c.longFold.has(s.foldRun.h, s.c.key) {
		s.coverEncoded(longWindow)
	}
	if s.b64State == root {
		return
	}
	if n := int(enc.out[s.b64State]); n > 0 {
		s.coverEncoded(n)
	}
}

func (s *Stream) endEncodedMatch() {
	s.b64State = root
	s.foldRun.reset()
}

func (s *Stream) coverEncoded(n int) {
	live := s.marks[s.head:]
	for _, abs := range live[max(len(live)-n, 0):] {
		s.covered[abs-s.base] = true
	}
}

func (s *Stream) holdBack() int {
	keep := int(s.c.ac.keep[s.state])
	if s.c.longPlain != nil {
		keep = max(keep, min(longWindow-1, len(s.pending)))
	}
	left := int(s.c.b64.keep[s.b64State])
	if s.c.longFold != nil {
		left = max(left, min(longWindow-1, s.foldRun.n))
	}
	live := s.marks[s.head:]
	if left > 0 && len(live) > 0 {
		first := live[max(len(live)-left, 0)]
		span := len(s.pending) - int(first-s.base)
		if span > MaxHeldBytes {
			s.endEncodedMatch()
			span = 0
		}
		keep = max(keep, span)
	}
	return keep
}

func (s *Stream) Write(p []byte) ([]byte, error) {
	if s.closed {
		return nil, ErrStreamClosed
	}
	s.refresh()
	if s.c.idle() && len(s.pending) == 0 {
		return append([]byte(nil), p...), nil
	}
	base := len(s.pending)
	s.pending = append(s.pending, p...)
	s.covered = append(s.covered, make([]bool, len(p))...)
	for i, b := range p {
		s.scan(base+i, b)
	}
	return s.emit(len(s.pending) - s.holdBack()), nil
}

func (s *Stream) Close() []byte {
	if s.closed {
		return nil
	}
	s.refresh()
	out := s.emit(len(s.pending))
	s.resetState()
	s.closed = true
	return out
}

func (s *Stream) Pending() int { return len(s.pending) }

func (s *Stream) trimMarks() {
	for s.head < len(s.marks) && s.marks[s.head] < s.base {
		s.head++
	}
	if s.head >= compactThreshold && s.head*2 >= len(s.marks) {
		s.marks = append(s.marks[:0], s.marks[s.head:]...)
		s.head = 0
	}
}

func (s *Stream) emit(n int) []byte {
	if n <= 0 {
		return nil
	}
	out := make([]byte, 0, n)
	for i := 0; i < n; {
		if !s.covered[i] {
			out = append(out, s.pending[i])
			i++
			continue
		}
		continues := i == 0 && s.inMask
		for i < n && s.covered[i] {
			i++
		}
		if !continues {
			out = append(out, Replacement...)
		}
	}
	s.inMask = s.covered[n-1]
	s.pending = append(s.pending[:0], s.pending[n:]...)
	s.covered = append(s.covered[:0], s.covered[n:]...)
	s.base += int64(n)
	s.trimMarks()
	return out
}
