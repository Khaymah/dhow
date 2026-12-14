package keys_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	dbtest "github.com/Khaymah/dhow/apps/server/internal/Database/Testing"
)

func TestAFreshKeyringWasNeverRotated(t *testing.T) {
	pool := dbtest.NewPool(t)
	v1, err := keys.GenerateKeyring(1)
	require.NoError(t, err)
	m := managerFor(t, pool, v1)
	_, err = m.Register(t.Context())
	require.NoError(t, err)

	st, err := m.Status(t.Context())
	require.NoError(t, err)
	assert.NotNil(t, st.LastRotatedAt, "the first activation is still recorded")
	assert.Nil(t, st.RotatedAt, "one activation is not a rotation")
}

func TestActivatingASecondVersionMarksTheKeyringAsRotated(t *testing.T) {
	pool := dbtest.NewPool(t)
	v1, err := keys.GenerateKeyring(1)
	require.NoError(t, err)
	_, err = managerFor(t, pool, v1).Register(t.Context())
	require.NoError(t, err)
	both, _, err := v1.WithNextVersion()
	require.NoError(t, err)
	server := managerFor(t, pool, both)
	_, err = server.Register(t.Context())
	require.NoError(t, err)

	before, err := server.Status(t.Context())
	require.NoError(t, err)
	assert.Nil(t, before.RotatedAt, "a pending version is not a rotation")

	_, err = server.Activate(t.Context(), 2, staleSeconds)
	require.NoError(t, err)
	after, err := server.Status(t.Context())
	require.NoError(t, err)
	require.NotNil(t, after.RotatedAt)
	assert.Equal(t, after.LastRotatedAt, after.RotatedAt)
}

func TestAFinishedRekeyMarksTheKeyringAsRotated(t *testing.T) {
	provider, err := keys.NewFake(1)
	require.NoError(t, err)
	f := newRekeyFixture(t, provider, 1, 1)
	before, err := f.manager.Status(t.Context())
	require.NoError(t, err)
	assert.Nil(t, before.RotatedAt)

	_, err = f.manager.Rekey(t.Context(), f.pool, f.values, f.registry, keys.RekeyOptions{Wait: noWait})
	require.NoError(t, err)
	after, err := f.manager.Status(t.Context())
	require.NoError(t, err)
	assert.NotNil(t, after.RotatedAt)
}
