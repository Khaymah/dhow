package tufrepo

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"
)

const (
	OnlineWarning  = 48 * time.Hour
	OfflineWarning = 30 * 24 * time.Hour
	ExpiryLabel    = "feed-expiry"
	MismatchLabel  = "feed-mismatch"
)

type RoleStatus struct {
	Role      string
	Version   int64
	Expires   time.Time
	Remaining time.Duration
	Warning   time.Duration
	Low       bool
	Missing   bool
}

type Issue struct {
	Title string
	Body  string
}

type ExpiryReport struct {
	Roles       []RoleStatus
	NeedsResign bool
	Issue       *Issue
}

func expiryOf(dir, role string, version int64, warning time.Duration, now time.Time) RoleStatus {
	status := RoleStatus{Role: role, Warning: warning, Missing: true, Low: true}
	name := TimestampFile
	if version > 0 {
		name = VersionedName(version, role)
	}
	data, err := ReadMeta(dir, name)
	if err != nil {
		return status
	}
	var expires time.Time
	var got int64
	switch role {
	case metadata.TIMESTAMP:
		var m *metadata.Metadata[metadata.TimestampType]
		if m, err = metadata.Timestamp().FromBytes(data); err == nil {
			expires, got = m.Signed.Expires, m.Signed.Version
		}
	case metadata.SNAPSHOT:
		var m *metadata.Metadata[metadata.SnapshotType]
		if m, err = metadata.Snapshot().FromBytes(data); err == nil {
			expires, got = m.Signed.Expires, m.Signed.Version
		}
	case metadata.TARGETS:
		var m *metadata.Metadata[metadata.TargetsType]
		if m, err = metadata.Targets().FromBytes(data); err == nil {
			expires, got = m.Signed.Expires, m.Signed.Version
		}
	default:
		var m *metadata.Metadata[metadata.RootType]
		if m, err = metadata.Root().FromBytes(data); err == nil {
			expires, got = m.Signed.Expires, m.Signed.Version
		}
	}
	if err != nil {
		return status
	}
	status.Missing = false
	status.Version, status.Expires = got, expires
	status.Remaining = expires.Sub(now)
	status.Low = status.Remaining < warning
	return status
}

func CheckExpiry(dir string, now time.Time) (ExpiryReport, error) {
	var report ExpiryReport
	latest := map[string]int64{}
	for _, role := range []string{"root", "targets", "snapshot"} {
		v, err := Latest(dir, role)
		if err != nil {
			return report, err
		}
		latest[role] = v
	}
	report.Roles = []RoleStatus{
		expiryOf(dir, metadata.TIMESTAMP, 0, OnlineWarning, now),
		expiryOf(dir, metadata.SNAPSHOT, latest["snapshot"], OnlineWarning, now),
		expiryOf(dir, metadata.TARGETS, latest["targets"], OfflineWarning, now),
		expiryOf(dir, metadata.ROOT, latest["root"], OfflineWarning, now),
	}
	var low []RoleStatus
	for _, status := range report.Roles {
		if status.Low {
			low = append(low, status)
		}
		if status.Low && (status.Role == metadata.TIMESTAMP || status.Role == metadata.SNAPSHOT) {
			report.NeedsResign = true
		}
	}
	if len(low) > 0 {
		report.Issue = expiryIssue(low, now)
	}
	return report, nil
}

func expiryIssue(low []RoleStatus, now time.Time) *Issue {
	sort.Slice(low, func(i, j int) bool { return low[i].Role < low[j].Role })
	var body strings.Builder
	body.WriteString("The signed update feed is close to its expiry, or a part of it is missing.\n\n")
	body.WriteString("| Role | Version | Expires | Remaining | Limit |\n|---|---|---|---|---|\n")
	for _, s := range low {
		if s.Missing {
			fmt.Fprintf(&body, "| %s | - | missing | - | %s |\n", s.Role, s.Warning)
			continue
		}
		fmt.Fprintf(&body, "| %s | %d | %s | %s | %s |\n", s.Role, s.Version, s.Expires.UTC().Format(time.RFC3339), s.Remaining.Round(time.Minute), s.Warning)
	}
	body.WriteString("\nThe timestamp and snapshot are signed again by the feed workflow. The targets and the root need the offline keys: see docs/security/release-keys.md.\n")
	fmt.Fprintf(&body, "\nChecked at %s.\n", now.UTC().Format(time.RFC3339))
	return &Issue{Title: "The update feed is close to its expiry", Body: body.String()}
}
