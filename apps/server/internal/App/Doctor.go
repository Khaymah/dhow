package app

import (
	"context"
	"log/slog"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	instancesettings "github.com/Khaymah/dhow/apps/server/internal/Core/Settings"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	system "github.com/Khaymah/dhow/apps/server/internal/Modules/System"
	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
)

type hostReports struct{ service *updates.Service }

func (h hostReports) HostReport(ctx context.Context) (installer.HostReport, bool) {
	if h.service == nil {
		return installer.HostReport{}, false
	}
	facts, state, err := h.service.Host(ctx)
	switch {
	case state == updates.HostNotApplicable:
		return installer.HostReport{}, false
	case err != nil || state == updates.HostMissing:
		return installer.HostReport{}, true
	default:
		return installer.HostReport{Facts: facts, Found: true}, true
	}
}

type settingSources struct{ store *instancesettings.Store }

func (s settingSources) SettingSources() (installer.SettingSources, bool) {
	if s.store == nil {
		return installer.SettingSources{}, false
	}
	snap := s.store.Current()
	values := make(map[string]string, len(snap.Sources))
	for env, source := range snap.Sources {
		values[env] = string(source)
	}
	return installer.SettingSources{Values: values, Providers: len(snap.Oidc.Providers), ProvidersFrom: string(snap.Oidc.Source)}, true
}

type auditReports struct {
	db   sqlc.DBTX
	days int
	log  *slog.Logger
}

func (a auditReports) AuditFacts(ctx context.Context) (installer.AuditFacts, bool) {
	row, err := sqlc.New(a.db).GetAuditRetentionFacts(ctx, int32(a.days)) //nolint:gosec // The days are validated to at most 3650 at startup.
	if err != nil {
		a.log.WarnContext(ctx, "the audit retention facts could not be read", "error", err)
		return installer.AuditFacts{}, false
	}
	return installer.AuditFacts{Days: a.days, Expired: row.HasExpired, Pruned: row.HasAnchor}, true
}

func doctorFor(in Infra, updatesService *updates.Service, store *instancesettings.Store) system.DoctorOptions {
	dir := in.Config.Artifacts.BlobDir
	if dir == "" {
		dir = config.DefaultArtifacts().BlobDir
	}
	opts := system.DoctorOptions{
		Host: installer.NewHost(), StateDir: dir, Clock: sqlc.New(in.Pool), Now: in.Now,
		Hosts: hostReports{service: updatesService}, Audit: auditReports{db: in.Pool, days: in.Config.Audit.RetentionDays, log: in.Log}, Sources: settingSources{store: store},
	}
	if updatesService != nil {
		opts.Feed = updatesService
	}
	return opts
}
