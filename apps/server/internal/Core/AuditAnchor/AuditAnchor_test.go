package auditanchor_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	auditanchor "github.com/Khaymah/dhow/apps/server/internal/Core/AuditAnchor"
	anchortest "github.com/Khaymah/dhow/apps/server/internal/Core/AuditAnchor/Testing"
)

func sample() auditanchor.Anchor {
	hash := make([]byte, 32)
	hash[0] = 7
	return auditanchor.Anchor{
		ChainKey: "org:a", LastSeq: 10, LastHash: hash, PrunedCount: 4, PrunedThrough: time.Date(2026, 1, 2, 3, 4, 5, 678000, time.UTC),
	}
}

func TestEveryFieldChangesTheMessage(t *testing.T) {
	base := auditanchor.Message(sample())
	mutations := map[string]func(a *auditanchor.Anchor){
		"chain":   func(a *auditanchor.Anchor) { a.ChainKey = "org:b" },
		"seq":     func(a *auditanchor.Anchor) { a.LastSeq++ },
		"hash":    func(a *auditanchor.Anchor) { a.LastHash = append([]byte(nil), a.LastHash...); a.LastHash[31] = 1 },
		"pruned":  func(a *auditanchor.Anchor) { a.PrunedCount++ },
		"through": func(a *auditanchor.Anchor) { a.PrunedThrough = a.PrunedThrough.Add(time.Microsecond) },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			a := sample()
			mutate(&a)
			assert.NotEqual(t, base, auditanchor.Message(a))
		})
	}
}

func TestTheMessageSeparatesFieldsByLength(t *testing.T) {
	a, b := sample(), sample()
	a.ChainKey, b.ChainKey = "ab", "a"
	assert.NotEqual(t, auditanchor.Message(a), auditanchor.Message(b))
}

func TestSignThenCheck(t *testing.T) {
	ctx := context.Background()
	k := anchortest.New(t, 1, 2)
	seal, err := auditanchor.Sign(ctx, k, sample())
	require.NoError(t, err)
	require.NoError(t, auditanchor.Check(ctx, k, sample(), seal))

	changed := sample()
	changed.LastSeq++
	assert.ErrorIs(t, auditanchor.Check(ctx, k, changed, seal), auditanchor.ErrMismatch)
	assert.ErrorIs(t, auditanchor.Check(ctx, k, sample(), auditanchor.Seal{}), auditanchor.ErrMissing)
	assert.ErrorIs(t, auditanchor.Check(ctx, nil, sample(), seal), auditanchor.ErrNoKeys)

	k.Activate(2)
	require.NoError(t, auditanchor.Check(ctx, k, sample(), seal))
	assert.ErrorIs(t, auditanchor.Check(ctx, k.Dropping(t, 1), sample(), seal), auditanchor.ErrKeyUnavailable)
}

func TestSignRefusesAShortHash(t *testing.T) {
	a := sample()
	a.LastHash = a.LastHash[:5]
	_, err := auditanchor.Sign(context.Background(), anchortest.New(t, 1), a)
	assert.Error(t, err)
}
