package system

import (
	"context"
	"sync"
	"time"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	i18n "github.com/Khaymah/dhow/apps/server/internal/Core/I18n"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/System/Gen"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/System/Models"
	"github.com/Khaymah/dhow/internal/buildinfo"
)

const DoctorCacheTTL = 2 * time.Second

const (
	doctorPath    = "/system/doctor"
	messageDoctor = "system.doctor.loaded"
)

type ClockSource interface {
	GetDatabaseTime(ctx context.Context) (time.Time, error)
}

type FeedReader interface {
	Facts(ctx context.Context) (installer.FeedFacts, bool)
}

type HostReader interface {
	HostReport(ctx context.Context) (installer.HostReport, bool)
}

type SourceReader interface {
	SettingSources() (installer.SettingSources, bool)
}

type AuditReader interface {
	AuditFacts(ctx context.Context) (installer.AuditFacts, bool)
}

type DoctorOptions struct {
	Audit    AuditReader
	Feed     FeedReader
	Hosts    HostReader
	Sources  SourceReader
	Stream   StreamReader
	Host     installer.System
	StateDir string
	Clock    ClockSource
	Now      func() time.Time
}

type doctorKey struct {
	checks bool
	lang   string
}

type doctorEntry struct {
	at     time.Time
	report models.DoctorReport
}

type DoctorService struct {
	health *HealthService
	build  buildinfo.Info
	opts   DoctorOptions
	mu     sync.Mutex
	cache  map[doctorKey]doctorEntry
}

func NewDoctorService(health *HealthService, build buildinfo.Info, opts DoctorOptions) *DoctorService {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &DoctorService{health: health, build: build, opts: opts, cache: map[doctorKey]doctorEntry{}}
}

func buildOf(info buildinfo.Info) models.Build {
	return models.Build{Version: info.Version, Commit: info.Commit, BuiltAt: info.BuiltAt}
}

func (s *DoctorService) Report(ctx context.Context, withChecks bool) models.DoctorReport {
	key := doctorKey{checks: withChecks, lang: installerLang(i18n.LocaleFrom(ctx))}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opts.Now()
	if e, ok := s.cache[key]; ok && now.Sub(e.at) < DoctorCacheTTL && now.Sub(e.at) >= 0 {
		return e.report
	}
	report := s.compute(ctx, withChecks)
	s.cache[key] = doctorEntry{at: now, report: report}
	return report
}

func (s *DoctorService) compute(ctx context.Context, withChecks bool) models.DoctorReport {
	health := s.health.Readiness(ctx)
	report := models.DoctorReport{Build: buildOf(s.build), Health: health}
	if withChecks {
		report.Checks = s.checks(ctx, health)
	}
	return report
}

func (s *DoctorService) checks(ctx context.Context, health models.HealthStatus) []models.DoctorCheck {
	readiness := make([]installer.ReadinessResult, 0, len(health.Checks))
	for _, c := range health.Checks {
		readiness = append(readiness, installer.ReadinessResult{Name: string(c.Name), Ok: c.Ok})
	}
	in := installer.ServerInputs{Readiness: readiness, StateDir: s.opts.StateDir, Sys: s.opts.Host, Now: s.opts.Now}
	if s.opts.Clock != nil {
		in.DatabaseTime = s.opts.Clock.GetDatabaseTime
	}
	if s.opts.Feed != nil {
		if facts, ok := s.opts.Feed.Facts(ctx); ok {
			in.Feed = &facts
		}
	}
	if s.opts.Hosts != nil {
		if report, applicable := s.opts.Hosts.HostReport(ctx); applicable {
			in.Host = &report
		}
	}
	if s.opts.Sources != nil {
		if sources, known := s.opts.Sources.SettingSources(); known {
			in.Sources = &sources
		}
	}
	if s.opts.Stream != nil {
		if facts, known := s.opts.Stream.StreamFacts(); known {
			in.Stream = &facts
		}
	}
	if s.opts.Audit != nil {
		if facts, known := s.opts.Audit.AuditFacts(ctx); known {
			in.Audit = &facts
		}
	}
	locale := i18n.LocaleFrom(ctx)
	found := installer.ServerChecks(ctx, in, installer.NewMessages(installerLang(locale)))
	out := make([]models.DoctorCheck, 0, len(found))
	for _, c := range found {
		check := models.DoctorCheck{Code: c.Code, Status: statusOf(c.Severity), Title: c.Title, Fix: c.Fix}
		if c.Severity >= installer.SeverityWarn {
			check.DocsPath = i18n.DoctorDocsPath(locale, c.Code)
		}
		out = append(out, check)
	}
	return out
}

func installerLang(l i18n.Locale) string {
	if l == i18n.En {
		return installer.LangEn
	}
	return installer.LangAr
}

func statusOf(s installer.Severity) models.DoctorStatus {
	switch s {
	case installer.SeverityOK:
		return models.DoctorOK
	case installer.SeverityInfo:
		return models.DoctorInfo
	case installer.SeverityWarn:
		return models.DoctorWarn
	default:
		return models.DoctorFail
	}
}

func (c *Controller) WithDoctor(d *DoctorService) *Controller {
	c.doctor = d
	return c
}

func (c *Controller) GetDoctor(ctx context.Context, _ gen.GetDoctorRequestObject) (gen.GetDoctorResponseObject, error) {
	subject, _ := auth.SubjectFrom(ctx)
	owner := policy.CanInstance(subject, policy.InstanceSettingsManage, policy.InstanceSettings{})
	data := doctorToGen(c.doctor.Report(ctx, owner), owner)
	return gen.GetDoctor200JSONResponse{Success: true, Message: ptr(messageDoctor), Data: &data}, nil
}

func doctorToGen(r models.DoctorReport, withChecks bool) gen.DoctorReport {
	out := gen.DoctorReport{ServerBuild: buildToGen(r.Build), Health: healthToGen(r.Health)}
	if !withChecks {
		return out
	}
	checks := make([]gen.DoctorCheck, 0, len(r.Checks))
	for _, c := range r.Checks {
		item := gen.DoctorCheck{Code: c.Code, Status: gen.DoctorStatus(c.Status), Title: c.Title}
		if c.Fix != "" {
			item.Fix = ptr(c.Fix)
		}
		if c.DocsPath != "" {
			item.DocsPath = ptr(c.DocsPath)
		}
		checks = append(checks, item)
	}
	out.Checks = &checks
	return out
}

func buildToGen(b models.Build) gen.ServerBuild {
	out := gen.ServerBuild{Version: b.Version, Commit: b.Commit}
	if !b.BuiltAt.IsZero() {
		out.BuiltAt = ptr(b.BuiltAt)
	}
	return out
}
