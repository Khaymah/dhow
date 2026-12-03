package masking

type Finder struct {
	c        *compiled
	state    int32
	b64State int32
}

func (m *Masker) Finder() *Finder { return &Finder{c: m.current.Load(), state: root, b64State: root} }

func (f *Finder) Reset() { f.state, f.b64State = root, root }

func (f *Finder) Found(p []byte) bool {
	if f.Empty() {
		return false
	}
	for _, b := range p {
		f.state = f.c.ac.step(f.state, b)
		if f.c.ac.out[f.state] > 0 {
			return true
		}
		if isBreak(b) {
			continue
		}
		f.b64State = f.c.b64.step(f.b64State, b)
		if f.c.b64.out[f.b64State] > 0 {
			return true
		}
	}
	return false
}

func (f *Finder) Empty() bool { return f.c.ac.empty() && f.c.b64.empty() }
