package streams

import (
	"sync"

	"github.com/google/uuid"
)

type Revocations struct {
	mu   sync.Mutex
	subs map[uuid.UUID]map[chan struct{}]struct{}
}

func NewRevocations() *Revocations {
	return &Revocations{subs: map[uuid.UUID]map[chan struct{}]struct{}{}}
}

type Watch struct {
	changed chan struct{}
	stop    func()
}

func (w *Watch) Changed() <-chan struct{} { return w.changed }

func (w *Watch) Stop() { w.stop() }

func (r *Revocations) Watch(org uuid.UUID) *Watch {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	if r.subs[org] == nil {
		r.subs[org] = map[chan struct{}]struct{}{}
	}
	r.subs[org][ch] = struct{}{}
	r.mu.Unlock()
	var once sync.Once
	return &Watch{changed: ch, stop: func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			delete(r.subs[org], ch)
			if len(r.subs[org]) == 0 {
				delete(r.subs, org)
			}
		})
	}}
}

func (r *Revocations) Bump(org uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	poke(r.subs[org])
}

func (r *Revocations) BumpAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, chans := range r.subs {
		poke(chans)
	}
}

func poke(chans map[chan struct{}]struct{}) {
	for ch := range chans {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
