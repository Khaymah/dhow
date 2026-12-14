package installer

import (
	"context"
	"time"

	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
	engine "github.com/Khaymah/dhow/internal/installer"
)

const (
	CheckDisk  = "disk"
	CheckMPTCP = "mptcp"
	CheckClock = "clock"

	clockSkewWarn = 5 * time.Second
	clockSkewFail = 30 * time.Second
)

type ReadinessResult struct {
	Name string
	Ok   bool
}

func ReadinessFinding(m Messages, name string, healthy bool) Finding {
	title := m.T(KeyCheckNamed, name)
	if healthy {
		return ok(title)
	}
	f := Finding{Severity: SeverityFail, Title: title, Advice: m.T(KeyAdviceLogs)}
	if name == readyCheckSettings {
		f.Advice = m.T(KeyAdviceSettings)
	}
	return f
}

func DiskFinding(m Messages, title string, free uint64, err error) Finding {
	switch {
	case err != nil:
		return Finding{Severity: SeverityInfo, Title: title, Detail: err.Error()}
	case free < diskFailFree:
		return Finding{Severity: SeverityFail, Title: title, Detail: m.T(KeyDiskFree, free/(1<<20)), Advice: m.T(KeyAdviceDisk)}
	case free < diskWarnFree:
		return Finding{Severity: SeverityWarn, Title: title, Detail: m.T(KeyDiskFree, free/(1<<20)), Advice: m.T(KeyAdviceDisk)}
	default:
		return ok(title)
	}
}

func ClockFinding(m Messages, serverNow, databaseNow time.Time) Finding {
	title := m.T(KeyCheckClock)
	skew := serverNow.Sub(databaseNow).Abs()
	switch {
	case skew >= clockSkewFail:
		return Finding{Severity: SeverityFail, Title: title, Advice: m.T(KeyAdviceClock)}
	case skew >= clockSkewWarn:
		return Finding{Severity: SeverityWarn, Title: title, Advice: m.T(KeyAdviceClock)}
	default:
		return ok(title)
	}
}

type ServerCheck struct {
	Code     string
	Severity Severity
	Title    string
	Fix      string
}

type ServerInputs struct {
	Readiness    []ReadinessResult
	StateDir     string
	Sys          System
	Now          func() time.Time
	DatabaseTime func(ctx context.Context) (time.Time, error)
	Feed         *FeedFacts
	Host         *HostReport
	Sources      *SettingSources
	Stream       *StreamFacts
	Audit        *AuditFacts
}

type HostReport struct {
	Facts HostFacts
	Found bool
}

type SettingSources struct {
	Values        map[string]string
	Providers     int
	ProvidersFrom string
}

func ServerChecks(ctx context.Context, in ServerInputs, m Messages) []ServerCheck {
	out := make([]ServerCheck, 0, len(in.Readiness)+3)
	for _, r := range in.Readiness {
		out = append(out, serverCheck(r.Name, ReadinessFinding(m, r.Name, r.Ok)))
	}
	if in.Feed != nil {
		out = append(out, serverCheck(CheckUpdateFeed, FeedFinding(m, *in.Feed)))
		if f, found := FeedClockFinding(m, *in.Feed); found {
			out = append(out, serverCheck(CheckUpdateClock, f))
		}
	}
	out = append(out, hostChecks(in, m)...)
	if in.Audit != nil {
		out = append(out, serverCheck(CheckAuditRetention, AuditFinding(m, *in.Audit)))
	}
	if in.Sys == nil {
		out = append(out, streamChecks(in, m)...)
		return append(out, sourceChecks(in, m)...)
	}
	if in.StateDir != "" {
		free, err := in.Sys.FreeBytes(in.StateDir)
		out = append(out, serverCheck(CheckDisk, DiskFinding(m, m.T(KeyCheckStateDisk), free, err)))
	}
	if in.DatabaseTime != nil && in.Now != nil {
		if dbNow, err := in.DatabaseTime(ctx); err == nil {
			out = append(out, serverCheck(CheckClock, ClockFinding(m, in.Now(), dbNow)))
		}
	}
	out = append(out, serverCheck(CheckMPTCP, engine.KernelMPTCP(in.Sys, m)))
	out = append(out, streamChecks(in, m)...)
	return append(out, sourceChecks(in, m)...)
}

func hostChecks(in ServerInputs, m Messages) []ServerCheck {
	if in.Host == nil {
		return nil
	}
	now := time.Now()
	if in.Now != nil {
		now = in.Now()
	}
	report := in.Host
	out := []ServerCheck{serverCheck(CheckUpdateHelper, HostReportFinding(m, report.Facts, report.Found, now))}
	if !HostFactsFresh(report.Facts, report.Found, now) {
		return out
	}
	for _, c := range HostFindings(m, report.Facts, now) {
		out = append(out, serverCheck(c.Code, c.Finding))
	}
	return out
}

func streamChecks(in ServerInputs, m Messages) []ServerCheck {
	if in.Stream == nil || in.Now == nil {
		return nil
	}
	f, found := StreamFinding(m, *in.Stream, in.Now())
	if !found {
		return nil
	}
	return []ServerCheck{serverCheck(CheckLiveStream, f)}
}

func sourceChecks(in ServerInputs, m Messages) []ServerCheck {
	if in.Sources == nil {
		return nil
	}
	keys := settingspec.Keys()
	out := make([]ServerCheck, 0, len(keys)+1)
	for _, k := range keys {
		out = append(out, serverCheck(CheckSettingPrefix+k.Env, SettingSourceFinding(m, k.Env, in.Sources.Values[k.Env])))
	}
	return append(out, serverCheck(CheckProviders, ProvidersSourceFinding(m, in.Sources.Providers, in.Sources.ProvidersFrom)))
}

func serverCheck(code string, f Finding) ServerCheck {
	c := ServerCheck{Code: code, Severity: f.Severity, Title: f.Title}
	if f.Severity >= SeverityWarn {
		c.Fix = f.Advice
	}
	return c
}
