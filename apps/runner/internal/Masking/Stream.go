package masking

func isBreak(b byte) bool { return b == '\n' || b == '\r' }

type Stream struct {
	m        *Masker
	c        *compiled
	state    int32
	b64State int32
	plainRun roller
	b64Run   roller
	pending  []byte
	covered  []bool
	inMask   bool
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
	s.state, s.b64State = root, root
	s.plainRun.reset()
	s.b64Run.reset()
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
			for i := at - n + 1; i <= at; i++ {
				s.covered[i] = true
			}
		}
	}
	if s.c.longPlain != nil && s.plainRun.push(b) && s.c.longPlain.has(s.plainRun.h) {
		for i := at - longWindow + 1; i <= at; i++ {
			s.covered[i] = true
		}
	}
	if isBreak(b) {
		return
	}
	if s.c.longB64 != nil && s.b64Run.push(b) && s.c.longB64.has(s.b64Run.h) {
		s.coverEncoded(at, longWindow)
	}
	enc := s.c.b64
	if s.b64State == root {
		s.b64State = enc.rootTo[b]
	} else {
		s.b64State = enc.step(s.b64State, b)
	}
	if s.b64State == root {
		return
	}
	if n := int(enc.out[s.b64State]); n > 0 {
		s.coverEncoded(at, n)
	}
}

func (s *Stream) coverEncoded(at, n int) {
	for i := at; i >= 0 && n > 0; i-- {
		if !isBreak(s.pending[i]) {
			s.covered[i] = true
			n--
		}
	}
}

func (s *Stream) holdBack() int {
	keep := int(s.c.ac.keep[s.state])
	if s.c.longPlain != nil {
		keep = max(keep, min(longWindow-1, len(s.pending)))
	}
	left := int(s.c.b64.keep[s.b64State])
	if s.c.longB64 != nil {
		left = max(left, longWindow-1)
	}
	held := 0
	for i := len(s.pending) - 1; i >= 0 && left > 0; i-- {
		held++
		if !isBreak(s.pending[i]) {
			left--
		}
	}
	return max(keep, held)
}

func (s *Stream) Write(p []byte) []byte {
	s.refresh()
	if s.c.idle() && len(s.pending) == 0 {
		return append([]byte(nil), p...)
	}
	base := len(s.pending)
	s.pending = append(s.pending, p...)
	s.covered = append(s.covered, make([]bool, len(p))...)
	for i, b := range p {
		s.scan(base+i, b)
	}
	return s.emit(len(s.pending) - s.holdBack())
}

func (s *Stream) Flush() []byte {
	s.refresh()
	out := s.emit(len(s.pending))
	s.resetState()
	return out
}

func (s *Stream) Pending() int { return len(s.pending) }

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
	return out
}
