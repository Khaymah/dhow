package anchortest

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
)

type activeStore struct {
	keys.Store
	version atomic.Int32
}

func (s *activeStore) ActiveKekVersion(context.Context) (int32, error) { return s.version.Load(), nil }

type Keys struct {
	*keys.Macs
	ring  *keys.Keyring
	store *activeStore
}

func New(t *testing.T, versions ...int32) *Keys {
	t.Helper()
	ring, err := keys.GenerateKeyring(versions...)
	require.NoError(t, err)
	return fromRing(t, ring, ring.Versions()[0])
}

func fromRing(t *testing.T, ring *keys.Keyring, active int32) *Keys {
	t.Helper()
	provider, err := keys.NewFakeFrom(ring)
	require.NoError(t, err)
	store := &activeStore{}
	store.version.Store(active)
	return &Keys{Macs: keys.NewMacs(store, provider), ring: ring, store: store}
}

func (k *Keys) Activate(version int32) { k.store.version.Store(version) }

func (k *Keys) Dropping(t *testing.T, version int32) *Keys {
	t.Helper()
	prefix := []byte(fmt.Sprintf("kek %s ", strconv.Itoa(int(version))))
	var kept []byte
	for _, line := range bytes.SplitAfter(k.ring.Marshal(), []byte("\n")) {
		if len(line) > 0 && !bytes.HasPrefix(line, prefix) {
			kept = append(kept, line...)
		}
	}
	ring, err := keys.ParseKeyring(kept)
	require.NoError(t, err)
	return fromRing(t, ring, k.store.version.Load())
}
