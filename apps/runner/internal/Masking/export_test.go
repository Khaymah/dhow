package masking

func (m *Masker) SetHeldCap(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.heldCap = n
	m.rebuild()
}
