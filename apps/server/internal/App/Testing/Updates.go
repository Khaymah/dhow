package apptest

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

type unreachableSource struct{}

func (unreachableSource) Fetch(context.Context, string, int64, string) (updatefeed.Document, error) {
	return updatefeed.Document{}, fmt.Errorf("%w: the test feed is never reached", updatefeed.ErrUnreachable)
}

func unreachableFeed(t testing.TB) *updatefeed.Client {
	t.Helper()
	client, err := updatefeed.New(updatefeed.Options{Metadata: unreachableSource{}, Targets: unreachableSource{}})
	require.NoError(t, err)
	return client
}
