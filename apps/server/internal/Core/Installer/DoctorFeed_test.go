package installer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDoctorReportsTheUpdateFeedFromTheEnvironmentAndTheDatabase(t *testing.T) {
	now := time.Now()
	recent, old, expired := now.Add(-time.Hour), now.Add(-5*24*time.Hour), now.Add(-time.Minute)
	tests := []struct {
		name string
		env  string
		db   fakeDB
		want string
		none bool
	}{
		{"the check is off in env", "DHOW_UPDATE_CHECK=off\n", fakeDB{}, "The update check is off", false},
		{"the check is off in the dashboard", "", fakeDB{feed: StoredFeed{CheckOff: true}}, "The update check is off", false},
		{"never checked", "", fakeDB{}, "The server has not checked for updates yet", false},
		{"verified", "", fakeDB{feed: StoredFeed{CheckedAt: &recent, VerifiedAt: &recent}}, "Update feed verification", false},
		{"not verified for days", "", fakeDB{feed: StoredFeed{CheckedAt: &recent, VerifiedAt: &old}}, "more than 3 days", false},
		{"expired", "", fakeDB{feed: StoredFeed{CheckedAt: &recent, VerifiedAt: &recent, ExpiresAt: &expired}}, "has run out", false},
		{"a refused signature", "", fakeDB{feed: StoredFeed{CheckedAt: &recent, ErrorCode: "FEED_SIGNATURE_INVALID"}}, "FEED_SIGNATURE_INVALID", false},
		{"clock skew", "", fakeDB{feed: StoredFeed{CheckedAt: &recent, VerifiedAt: &recent, ClockSkewed: true}}, "the update feed server reported", false},
		{"the database is unreachable", "", fakeDB{err: errors.New("connection refused")}, "could not be read from the database", false},
		{"a state that could not be opened", "", fakeDB{feed: StoredFeed{CheckedAt: &recent, VerifiedAt: &recent, StateReset: true}}, "could not be opened", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, _ := installedHost(t)
			f.put(EnvFilePath, f.content(EnvFilePath)+tt.env, 0o600)
			app, out := newApp(f, "")
			app.DB = tt.db
			_ = app.Doctor(context.Background(), DoctorOptions{})
			if tt.none {
				assert.NotContains(t, out.String(), "update feed")
				assert.NotContains(t, out.String(), "update check")
				return
			}
			assert.Contains(t, out.String(), tt.want)
		})
	}
}
