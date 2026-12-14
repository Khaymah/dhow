package keys

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
)

const (
	macInfo       = "dhow/mac/v1/"
	maxMacPurpose = 100
	MacBytes      = sha256.Size
)

var (
	ErrBadMacPurpose = errors.New("the MAC purpose must be 1 to 100 bytes")
	ErrMacKeyUnknown = errors.New("the keyring has no key for this MAC version")
	ErrMacMismatch   = errors.New("the MAC does not match")
)

type Macs struct {
	provider KeyProvider
	store    Store
}

func NewMacs(store Store, provider KeyProvider) *Macs {
	return &Macs{store: store, provider: provider}
}

func (m *Manager) Macs() *Macs { return NewMacs(NewPostgresStore(m.db), m.provider) }

func (m *Macs) Active(ctx context.Context) (int32, error) { return m.store.ActiveKekVersion(ctx) }

func (m *Macs) Sign(ctx context.Context, purpose string, msg []byte) (int32, []byte, error) {
	version, err := m.store.ActiveKekVersion(ctx)
	if err != nil {
		return 0, nil, err
	}
	mac, err := m.provider.Mac(ctx, version, purpose, msg)
	if err != nil {
		return 0, nil, err
	}
	return version, mac, nil
}

func (m *Macs) Verify(ctx context.Context, version int32, purpose string, msg, mac []byte) error {
	want, err := m.provider.Mac(ctx, version, purpose, msg)
	if err != nil {
		return err
	}
	if !hmac.Equal(want, mac) {
		return ErrMacMismatch
	}
	return nil
}

func (p *FileProvider) Mac(_ context.Context, version int32, purpose string, msg []byte) ([]byte, error) {
	if purpose == "" || len(purpose) > maxMacPurpose {
		return nil, ErrBadMacPurpose
	}
	key, ok := p.ring.key(version)
	if !ok {
		return nil, fmt.Errorf("%w: %d", ErrMacKeyUnknown, version)
	}
	sub, err := hkdf.Key(sha256.New, key, nil, macInfo+purpose, KeyBytes)
	if err != nil {
		return nil, fmt.Errorf("derive the MAC key: %w", err)
	}
	defer clear(sub)
	h := hmac.New(sha256.New, sub)
	h.Write(msg)
	return h.Sum(nil), nil
}
