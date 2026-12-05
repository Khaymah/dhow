package updates

import (
	"context"

	"github.com/google/uuid"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

const (
	tableFeedState     = "UpdateFeedState"
	columnFeedState    = "StateSealed"
	stateMaxPlaintext  = 131072
	stateMaxSealed     = 131328
	stateContextPrefix = "dhow/update-feed-state/"
)

func StateSpec() keys.Spec {
	return keys.Spec{
		Table: tableFeedState, Column: columnFeedState, Label: config.UpdateFeedStateSealLabel, Owner: keys.OwnerInstance,
		MaxPlaintext: stateMaxPlaintext, MaxSealed: stateMaxSealed,
	}
}

func stateContext(id uuid.UUID) []byte { return []byte(stateContextPrefix + id.String()) }

func ValueLocations() []keys.Location {
	return []keys.Location{
		keys.RowLocation[sqlc.ScanUpdateFeedStatesRow]{
			Of: StateSpec(),
			ScanRows: func(ctx context.Context, q *sqlc.Queries, after uuid.UUID, limit int32) ([]sqlc.ScanUpdateFeedStatesRow, error) {
				return q.ScanUpdateFeedStates(ctx, sqlc.ScanUpdateFeedStatesParams{After: after, Batch: limit})
			},
			Read: func(r sqlc.ScanUpdateFeedStatesRow) (uuid.UUID, keys.Owner, []byte, []byte) {
				return r.Id, keys.InstanceOwner(), stateContext(r.Id), r.Sealed
			},
			ReplaceRow: func(ctx context.Context, q *sqlc.Queries, id uuid.UUID, old, sealed []byte) (int64, error) {
				return q.ReplaceUpdateFeedStates(ctx, sqlc.ReplaceUpdateFeedStatesParams{Sealed: sealed, ID: id, Old: old})
			},
			CountByKeys: func(ctx context.Context, q *sqlc.Queries, ids [][]byte) (int64, error) {
				return q.CountUpdateFeedStatesUnder(ctx, ids)
			},
		},
	}
}
