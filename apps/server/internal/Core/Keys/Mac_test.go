package keys_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
)

func TestMacsSignWithTheActiveVersionAndVerifyUnderTheStoredOne(t *testing.T) {
	ctx := context.Background()
	provider, err := keys.NewFake(1, 2)
	require.NoError(t, err)
	store := newMemoryStore(1)
	macs := keys.NewMacs(store, provider)

	version, mac, err := macs.Sign(ctx, "p", []byte("message"))
	require.NoError(t, err)
	assert.EqualValues(t, 1, version)
	assert.Len(t, mac, keys.MacBytes)

	store.active = 2
	require.NoError(t, macs.Verify(ctx, version, "p", []byte("message"), mac))
	next, again, err := macs.Sign(ctx, "p", []byte("message"))
	require.NoError(t, err)
	assert.EqualValues(t, 2, next)
	assert.NotEqual(t, mac, again, "each KEK version derives its own MAC key")
}

func TestMacsRefuseWhatDoesNotMatch(t *testing.T) {
	ctx := context.Background()
	provider, err := keys.NewFake(1)
	require.NoError(t, err)
	macs := keys.NewMacs(newMemoryStore(1), provider)
	_, mac, err := macs.Sign(ctx, "p", []byte("message"))
	require.NoError(t, err)

	tests := []struct {
		name    string
		version int32
		purpose string
		msg     string
		mac     []byte
		wantErr error
	}{
		{"another message", 1, "p", "other", mac, keys.ErrMacMismatch},
		{"another purpose", 1, "q", "message", mac, keys.ErrMacMismatch},
		{"a truncated MAC", 1, "p", "message", mac[:16], keys.ErrMacMismatch},
		{"a version the keyring lacks", 7, "p", "message", mac, keys.ErrMacKeyUnknown},
		{"an empty purpose", 1, "", "message", mac, keys.ErrBadMacPurpose},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.ErrorIs(t, macs.Verify(ctx, tt.version, tt.purpose, []byte(tt.msg), tt.mac), tt.wantErr)
		})
	}
}

func TestMacKeysDifferFromTheKekCheckValue(t *testing.T) {
	ctx := context.Background()
	provider, err := keys.NewFake(1)
	require.NoError(t, err)
	check, err := provider.CheckValue(ctx, 1)
	require.NoError(t, err)
	mac, err := provider.Mac(ctx, 1, "p", []byte("dhow/kek-check/v1"))
	require.NoError(t, err)
	assert.NotEqual(t, check, mac)
}
