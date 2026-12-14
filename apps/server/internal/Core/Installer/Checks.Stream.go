package installer

import "time"

const (
	CheckLiveStream = "liveStream"

	StreamReportFresh = 24 * time.Hour
)

type StreamFacts struct {
	Delayed bool
	At      time.Time
}

func StreamFinding(m Messages, f StreamFacts, now time.Time) (Finding, bool) {
	age := now.Sub(f.At)
	if age >= StreamReportFresh {
		return Finding{}, false
	}
	title := m.T(KeyCheckLiveStream)
	if f.Delayed {
		return Finding{Severity: SeverityWarn, Title: title, Advice: m.T(KeyAdviceLiveStream)}, true
	}
	return ok(title), true
}
