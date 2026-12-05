package installer

const (
	CheckUpdateFeed  = "updateFeed"
	CheckUpdateClock = "updateClock"

	feedCodeSignature = "FEED_SIGNATURE_INVALID"
	feedCodeRollback  = "FEED_ROLLBACK"
)

type FeedFacts struct {
	Enabled     bool
	Checked     bool
	ErrorCode   string
	Stale       bool
	Expired     bool
	ClockSkewed bool
	StateReset  bool
}

func FeedFinding(m Messages, f FeedFacts) Finding {
	switch {
	case !f.Enabled:
		return Finding{Severity: SeverityInfo, Title: m.T(KeyCheckUpdateOff)}
	case f.ErrorCode == feedCodeSignature || f.ErrorCode == feedCodeRollback:
		return Finding{Severity: SeverityFail, Title: m.T(KeyCheckUpdateError, f.ErrorCode), Advice: m.T(KeyAdviceUpdateTrust)}
	case f.StateReset:
		return Finding{Severity: SeverityWarn, Title: m.T(KeyCheckUpdateReset), Advice: m.T(KeyAdviceUpdateReset)}
	case f.Expired:
		return Finding{Severity: SeverityWarn, Title: m.T(KeyCheckUpdateExpired), Advice: m.T(KeyAdviceUpdateFeed)}
	case f.ErrorCode != "":
		return Finding{Severity: SeverityWarn, Title: m.T(KeyCheckUpdateError, f.ErrorCode), Advice: m.T(KeyAdviceUpdateFeed)}
	case f.Stale:
		return Finding{Severity: SeverityWarn, Title: m.T(KeyCheckUpdateStale), Advice: m.T(KeyAdviceUpdateFeed)}
	case !f.Checked:
		return Finding{Severity: SeverityInfo, Title: m.T(KeyCheckUpdateNever)}
	default:
		return ok(m.T(KeyCheckUpdateFeed))
	}
}

func FeedClockFinding(m Messages, f FeedFacts) (Finding, bool) {
	if !f.Enabled || !f.Checked {
		return Finding{}, false
	}
	title := m.T(KeyCheckUpdateClock)
	if f.ClockSkewed {
		return Finding{Severity: SeverityWarn, Title: title, Advice: m.T(KeyAdviceUpdateClock)}, true
	}
	return ok(title), true
}
