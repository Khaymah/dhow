package installer

const CheckAuditRetention = "auditRetention"

type AuditFacts struct {
	Days    int
	Expired bool
	Pruned  bool
}

func AuditFinding(m Messages, f AuditFacts) Finding {
	title := m.T(KeyCheckAuditRetention, f.Days)
	if f.Expired && !f.Pruned {
		return Finding{Severity: SeverityWarn, Title: title, Advice: m.T(KeyAdviceAuditRetention, f.Days)}
	}
	return Finding{Severity: SeverityInfo, Title: title}
}
