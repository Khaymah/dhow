package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const storedStateFormat = 1

type storedState struct {
	Format           int       `json:"Format"`
	Root             []byte    `json:"Root"`
	RootVersion      int64     `json:"RootVersion"`
	TimestampVersion int64     `json:"TimestampVersion"`
	SnapshotVersion  int64     `json:"SnapshotVersion"`
	TargetsVersion   int64     `json:"TargetsVersion"`
	TimestampExpires time.Time `json:"TimestampExpires"`
	ETag             string    `json:"ETag"`
	VerifiedAt       time.Time `json:"VerifiedAt"`
}

func encodeState(s updatefeed.State) ([]byte, error) {
	raw, err := json.Marshal(storedState{
		Format: storedStateFormat, Root: s.Root, RootVersion: s.RootVersion, TimestampVersion: s.TimestampVersion,
		SnapshotVersion: s.SnapshotVersion, TargetsVersion: s.TargetsVersion, TimestampExpires: s.TimestampExpires,
		ETag: s.ETag, VerifiedAt: s.VerifiedAt,
	})
	if err != nil {
		return nil, fmt.Errorf("encode the update feed state: %w", err)
	}
	return raw, nil
}

func decodeState(raw []byte) (updatefeed.State, error) {
	var s storedState
	if err := json.Unmarshal(raw, &s); err != nil {
		return updatefeed.State{}, fmt.Errorf("decode the update feed state: %w", err)
	}
	if s.Format != storedStateFormat {
		return updatefeed.State{}, fmt.Errorf("the update feed state has format %d", s.Format)
	}
	return updatefeed.State{
		Root: s.Root, RootVersion: s.RootVersion, TimestampVersion: s.TimestampVersion, SnapshotVersion: s.SnapshotVersion,
		TargetsVersion: s.TargetsVersion, TimestampExpires: s.TimestampExpires, ETag: s.ETag, VerifiedAt: s.VerifiedAt,
	}, nil
}

func (s *Service) refresh(ctx context.Context, state updatefeed.State) (updatefeed.Result, error) {
	return s.feed.Refresh(ctx, state)
}

func (s *Service) release(ctx context.Context, version string, targets map[string]updatefeed.Target) (updatefeed.Release, error) {
	return s.feed.Release(ctx, version, targets)
}
