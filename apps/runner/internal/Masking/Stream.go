package masking

import "errors"

const (
	maxBreakRun      = 16
	maxBlankRun      = 256
	MaxHeldBytes     = 256 << 10
	compactThreshold = 1024
	noAttempt        = -1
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
	attempt  int64
	plainRun roller
	foldRun  roller
	pending  []byte
	covered  []bool
	off      int
	zero     int64
	marks    []int64
	head     int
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
	old := s.pending[s.off:]
	oldCovered := s.covered[s.off:]
	s.pending, s.covered = nil, nil
	s.marks, s.head, s.off, s.zero = nil, 0, 0, 0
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
	s.state, s.b64State, s.breaks, s.blanks, s.attempt = root, root, 0, 0, noAttempt
	s.plainRun.reset()
	s.foldRun.reset()
}

func (s *Stream) coverPlain(at, n int) {
	for i := max(at-n+1, s.off); i <= at; i++ {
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
	s.scanEncoded(at, b)
}

func (s *Stream) scanEncoded(at int, b byte) {
	enc := s.c.b64
	if s.b64State == root {
		s.b64State = enc.rootTo[b]
	} else {
		s.b64State = enc.step(s.b64State, b)
	}
	if s.b64State == root {
		s.attempt = noAttempt
		if s.c.longFold == nil {
			s.marks, s.head = s.marks[:0], 0
			return
		}
	}
	abs := s.zero + int64(at)
	s.marks = append(s.marks, abs)
	if s.c.longFold != nil && s.foldRun.push(b, s.c.key) && s.c.longFold.has(s.foldRun.h, s.c.key) {
		s.coverEncoded(longWindow)
	}
	if s.b64State == root {
		return
	}
	if s.attempt == noAttempt {
		s.attempt = abs
	}
	if n := int(enc.out[s.b64State]); n > 0 {
		s.coverEncoded(n)
	}
	if abs-s.attempt > int64(s.c.heldCap) {
		s.coverEncoded(int(enc.keep[s.b64State]))
		s.endEncodedMatch()
	}
}

func (s *Stream) endEncodedMatch() {
	s.b64State = root
	s.attempt = noAttempt
	s.foldRun.reset()
}

func (s *Stream) coverEncoded(n int) {
	live := s.marks[s.head:]
	for _, abs := range live[max(len(live)-n, 0):] {
		s.covered[abs-s.zero] = true
	}
}

func (s *Stream) held() int { return len(s.pending) - s.off }

func (s *Stream) holdBack() int {
	keep := int(s.c.ac.keep[s.state])
	if s.c.longPlain != nil {
		keep = max(keep, min(longWindow-1, s.held()))
	}
	left := int(s.c.b64.keep[s.b64State])
	if s.c.longFold != nil {
		left = max(left, min(longWindow-1, s.foldRun.n))
	}
	live := s.marks[s.head:]
	if left > 0 && len(live) > 0 {
		first := live[max(len(live)-left, 0)]
		keep = max(keep, len(s.pending)-int(first-s.zero))
	}
	return keep
}

func (s *Stream) Write(p []byte) ([]byte, error) {
	if s.closed {
		return nil, ErrStreamClosed
	}
	s.refresh()
	if s.c.idle() && s.held() == 0 {
		return append([]byte(nil), p...), nil
	}
	base := len(s.pending)
	s.pending = append(s.pending, p...)
	s.covered = append(s.covered, make([]bool, len(p))...)
	for i, b := range p {
		s.scan(base+i, b)
	}
	return s.emit(s.held() - s.holdBack()), nil
}

func (s *Stream) Close() []byte {
	if s.closed {
		return nil
	}
	s.refresh()
	out := s.emit(s.held())
	s.resetState()
	s.closed = true
	return out
}

func (s *Stream) Pending() int { return s.held() }

func (s *Stream) trimMarks() {
	for s.head < len(s.marks) && s.marks[s.head] < s.zero+int64(s.off) {
		s.head++
	}
	if s.head >= compactThreshold && s.head*2 >= len(s.marks) {
		s.marks = append(s.marks[:0], s.marks[s.head:]...)
		s.head = 0
	}
}

func (s *Stream) compact() {
	if s.off < compactThreshold || s.off*2 < len(s.pending) {
		return
	}
	s.pending = append(s.pending[:0], s.pending[s.off:]...)
	s.covered = append(s.covered[:0], s.covered[s.off:]...)
	s.zero += int64(s.off)
	s.off = 0
}

func (s *Stream) emit(n int) []byte {
	if n <= 0 {
		return nil
	}
	out := make([]byte, 0, n)
	end := s.off + n
	for i := s.off; i < end; {
		if !s.covered[i] {
			out = append(out, s.pending[i])
			i++
			continue
		}
		continues := i == s.off && s.inMask
		for i < end && s.covered[i] {
			i++
		}
		if !continues {
			out = append(out, Replacement...)
		}
	}
	s.inMask = s.covered[end-1]
	s.off = end
	s.trimMarks()
	s.compact()
	return out
}
