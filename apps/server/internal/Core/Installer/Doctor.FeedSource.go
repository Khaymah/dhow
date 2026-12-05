package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

const feedCodeExpired = "FEED_EXPIRED"

type StoredFeed struct {
	CheckOff    bool
	CheckedAt   *time.Time
	VerifiedAt  *time.Time
	ExpiresAt   *time.Time
	ErrorCode   string
	ClockSkewed bool
	StateReset  bool
}

type FeedReader interface {
	StoredFeed(ctx context.Context, url string) (StoredFeed, error)
}

func (PostgresChecker) StoredFeed(ctx context.Context, url string) (StoredFeed, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseCheckTimeout)
	defer cancel()
	pool, err := config.OpenDatabase(ctx, url)
	if err != nil {
		return StoredFeed{}, err
	}
	defer pool.Close()
	q := sqlc.New(pool)
	out := StoredFeed{}
	rows, err := q.ListInstanceSettings(ctx)
	if err != nil {
		return StoredFeed{}, fmt.Errorf("read instance settings: %w", err)
	}
	for _, r := range rows {
		if g, ok := settingspec.ParseGroup(r.Group); !ok || g != settingspec.GroupUpdates {
			continue
		}
		var fields map[string]string
		if err := json.Unmarshal(r.Value, &fields); err != nil {
			return StoredFeed{}, fmt.Errorf("update settings are not a JSON object: %w", err)
		}
		out.CheckOff = fields["Check"] == settingspec.UpdateCheckOff
	}
	row, err := q.GetUpdateFeedState(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return StoredFeed{}, fmt.Errorf("read the update feed state: %w", err)
	}
	out.CheckedAt, out.VerifiedAt, out.ExpiresAt = row.CheckedAt, row.VerifiedAt, row.TimestampExpiresAt
	out.ErrorCode, out.ClockSkewed, out.StateReset = row.LastErrorCode, row.ClockSkewed, row.StateResetAt != nil
	return out, nil
}

func (d Doctor) feedFindings(ctx context.Context) []Finding {
	fileValue := strings.TrimSpace(EnvValue(d.envEntries(), settingspec.EnvUpdateCheck))
	if fileValue == settingspec.UpdateCheckOff || d.UpdateCheck == settingspec.UpdateCheckOff {
		return []Finding{FeedFinding(d.M, FeedFacts{})}
	}
	reader, ok := d.Settings.(FeedReader)
	url, known := d.databaseURL()
	if !ok || !known {
		return nil
	}
	stored, err := reader.StoredFeed(ctx, url)
	if err != nil {
		return []Finding{{Severity: SeverityInfo, Title: d.M.T(KeyCheckUpdateUnknown)}}
	}
	facts := feedFactsOf(stored, time.Now())
	out := []Finding{FeedFinding(d.M, facts)}
	if clock, shown := FeedClockFinding(d.M, facts); shown {
		out = append(out, clock)
	}
	return out
}

func feedFactsOf(s StoredFeed, now time.Time) FeedFacts {
	facts := FeedFacts{
		Enabled: !s.CheckOff, Checked: s.CheckedAt != nil, ErrorCode: s.ErrorCode, ClockSkewed: s.ClockSkewed, StateReset: s.StateReset,
		Expired: s.ErrorCode == feedCodeExpired || (s.ExpiresAt != nil && now.After(*s.ExpiresAt)),
	}
	facts.Stale = facts.Enabled && ((s.VerifiedAt == nil && s.CheckedAt != nil) || (s.VerifiedAt != nil && now.Sub(*s.VerifiedAt) > config.UpdateStaleAfter))
	return facts
}
