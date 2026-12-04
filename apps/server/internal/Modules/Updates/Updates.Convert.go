package updates

import (
	"time"

	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates/Gen"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates/Models"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

func ptr[T any](v T) *T { return &v }

func releaseToGen(r updatefeed.Release) gen.UpdateRelease {
	date, err := time.Parse(time.RFC3339, r.Date)
	if err != nil {
		date = time.Time{}
	}
	actions := make([]gen.UpdateAction, 0, len(r.Actions))
	for _, a := range r.Actions {
		actions = append(actions, gen.UpdateAction{Key: a.Key, Url: a.Url})
	}
	advisories := append([]string{}, r.Security.Advisories...)
	out := gen.UpdateRelease{
		Version: r.Version, Date: date, Channel: gen.UpdateReleaseChannel(r.Channel), Kind: gen.UpdateReleaseKind(r.Kind),
		Security: gen.UpdateSecurity{Severity: gen.UpdateSecuritySeverity(r.Security.Severity), Advisories: advisories},
		Contract: r.Contract, Notes: gen.UpdateNotes{Ar: r.Notes.Ar, En: r.Notes.En}, Actions: actions,
	}
	out.Image = &gen.UpdateImage{Repository: r.Image.Repository, IndexDigest: r.Image.IndexDigest}
	if r.RequiresFrom != "" {
		out.RequiresFrom = ptr(r.RequiresFrom)
	}
	if r.NotesPath != "" {
		out.NotesPath = ptr(r.NotesPath)
	}
	return out
}

func statusToGen(s models.Status) gen.UpdateStatus {
	out := gen.UpdateStatus{
		Enabled: s.Enabled, Policy: gen.UpdateStatusPolicy(s.Policy), EffectivePolicy: gen.UpdateStatusEffectivePolicy(s.EffectivePolicy),
		Window: s.Window, Channel: gen.UpdateStatusChannel(s.Channel), Mirror: s.Mirror, Proxy: s.Proxy, CurrentVersion: s.CurrentVersion,
		Available: s.Available, CheckedAt: s.CheckedAt, VerifiedAt: s.VerifiedAt, NextCheckAt: s.NextCheckAt,
		TimestampExpiresAt: s.TimestampExpiresAt, Stale: s.Stale, Expired: s.Expired, ClockSkewed: s.ClockSkewed,
		ClockSkewSeconds: s.ClockSkewSeconds, Apply: applyToGen(s.Apply),
	}
	if s.LastErrorCode != "" {
		out.LastErrorCode = ptr(gen.UpdateStatusLastErrorCode(s.LastErrorCode))
	}
	if s.Latest != nil {
		out.Latest = ptr(releaseToGen(*s.Latest))
	}
	return out
}

func applyToGen(a models.Apply) gen.UpdateApply {
	out := gen.UpdateApply{
		Mode: gen.UpdateApplyMode(a.Mode), State: gen.UpdateApplyState(a.State), Step: a.Step, Code: a.Code,
		DatabaseRestored: a.DatabaseRestored, Commands: append([]string{}, a.Commands...), RollbackCommand: a.RollbackCommand,
		StartedAt: a.StartedAt, FinishedAt: a.FinishedAt, RollbackUntil: a.RollbackUntil,
	}
	if a.From != "" {
		out.From = ptr(a.From)
	}
	if a.To != "" {
		out.To = ptr(a.To)
	}
	return out
}
