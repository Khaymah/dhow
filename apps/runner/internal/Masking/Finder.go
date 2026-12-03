package masking

type Finder struct {
	c        *compiled
	state    int32
	b64State int32
	breaks   int
	pos      int64
	attempt  int64
	blanks   int
	plainRun roller
	foldRun  roller
}

func (m *Masker) Finder() *Finder { return &Finder{c: m.current.Load(), attempt: noAttempt} }

func (f *Finder) Reset() {
	f.state, f.b64State, f.breaks, f.blanks, f.pos, f.attempt = root, root, 0, 0, 0, noAttempt
	f.plainRun.reset()
	f.foldRun.reset()
}

func (f *Finder) Found(p []byte) bool {
	if f.Empty() {
		return false
	}
	for _, b := range p {
		if f.hit(b) {
			return true
		}
	}
	return false
}

func (f *Finder) hit(b byte) bool {
	f.pos++
	f.state = f.c.ac.step(f.state, b)
	if f.c.ac.out[f.state] > 0 {
		return true
	}
	if f.c.longPlain != nil && f.plainRun.push(b, f.c.key) && f.c.longPlain.has(f.plainRun.h, f.c.key) {
		return true
	}
	if isSkip(b) {
		if isBreak(b) {
			f.breaks++
		} else {
			f.blanks++
		}
		if f.breaks > maxBreakRun || f.blanks > maxBlankRun {
			f.endEncodedMatch()
		}
		return false
	}
	f.breaks, f.blanks = 0, 0
	if f.c.longFold != nil && f.foldRun.push(b, f.c.key) && f.c.longFold.has(f.foldRun.h, f.c.key) {
		return true
	}
	f.b64State = f.c.b64.step(f.b64State, b)
	if f.b64State == root {
		f.attempt = noAttempt
		return false
	}
	if f.attempt == noAttempt {
		f.attempt = f.pos
	}
	if f.c.b64.out[f.b64State] > 0 {
		return true
	}
	if f.pos-f.attempt > int64(f.c.heldCap) {
		held := int(f.c.b64.keep[f.b64State])
		f.endEncodedMatch()
		return held >= longWindow
	}
	return false
}

func (f *Finder) endEncodedMatch() {
	f.b64State = root
	f.attempt = noAttempt
	f.foldRun.reset()
}

func (f *Finder) Empty() bool { return f.c.idle() }
