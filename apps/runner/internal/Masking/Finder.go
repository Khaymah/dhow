package masking

type Finder struct {
	c        *compiled
	state    int32
	b64State int32
	plainRun roller
	b64Run   roller
}

func (m *Masker) Finder() *Finder { return &Finder{c: m.current.Load()} }

func (f *Finder) Reset() {
	f.state, f.b64State = root, root
	f.plainRun.reset()
	f.b64Run.reset()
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
	f.state = f.c.ac.step(f.state, b)
	if f.c.ac.out[f.state] > 0 {
		return true
	}
	if f.c.longPlain != nil && f.plainRun.push(b) && f.c.longPlain.has(f.plainRun.h) {
		return true
	}
	if isBreak(b) {
		return false
	}
	if f.c.longB64 != nil && f.b64Run.push(b) && f.c.longB64.has(f.b64Run.h) {
		return true
	}
	f.b64State = f.c.b64.step(f.b64State, b)
	return f.c.b64.out[f.b64State] > 0
}

func (f *Finder) Empty() bool { return f.c.idle() }
