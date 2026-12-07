package updates

import (
	"context"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

func encodeState(s updatefeed.State, key []byte) ([]byte, error) {
	return s.Encode(key)
}

func decodeState(raw, key []byte) (updatefeed.State, error) {
	return updatefeed.DecodeState(raw, key)
}

func (s *Service) refresh(ctx context.Context, state updatefeed.State) (updatefeed.Result, error) {
	return s.feed.Refresh(ctx, state)
}

func (s *Service) release(ctx context.Context, version string, targets map[string]updatefeed.Target) (updatefeed.Release, error) {
	return s.feed.Release(ctx, version, targets)
}
