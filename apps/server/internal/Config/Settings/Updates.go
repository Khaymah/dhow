package settingspec

import (
	"regexp"
	"strings"
)

const (
	UpdateCheckOn  = "on"
	UpdateCheckOff = "off"

	UpdatePolicyNotify   = "notify"
	UpdatePolicySecurity = "security"
	UpdatePolicyAll      = "all"

	UpdateChannelStable = "stable"
	UpdateChannelRC     = "rc"

	RuleUpdateCheck   = "updateCheck"
	RuleUpdatePolicy  = "updatePolicy"
	RuleUpdateWindow  = "updateWindow"
	RuleUpdateChannel = "updateChannel"
)

var updateWindowPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])-([01][0-9]|2[0-3]):([0-5][0-9])$`)

type Updates struct {
	Check   bool
	Policy  string
	Window  string
	Channel string
}

func (u Updates) EffectivePolicy() string { return UpdatePolicyNotify }

func parseUpdates(raw Raw) (Updates, []FieldError) {
	var out Updates
	var errs []FieldError
	add := func(e *FieldError) {
		if e != nil {
			errs = append(errs, *e)
		}
	}
	var e *FieldError
	out.Check, e = parseUpdateCheck(raw.Get(EnvUpdateCheck))
	add(e)
	out.Policy, e = parseOneOf(EnvUpdatePolicy, RuleUpdatePolicy, raw.Get(EnvUpdatePolicy), UpdatePolicyNotify,
		UpdatePolicyNotify, UpdatePolicySecurity, UpdatePolicyAll)
	add(e)
	out.Window, e = parseUpdateWindow(raw.Get(EnvUpdateWindow))
	add(e)
	out.Channel, e = parseOneOf(EnvUpdateChannel, RuleUpdateChannel, raw.Get(EnvUpdateChannel), UpdateChannelStable,
		UpdateChannelStable, UpdateChannelRC)
	add(e)
	if len(errs) > 0 {
		return Updates{}, errs
	}
	return out, nil
}

func parseUpdateCheck(v string) (bool, *FieldError) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", UpdateCheckOn:
		return true, nil
	case UpdateCheckOff:
		return false, nil
	default:
		return false, &FieldError{Env: EnvUpdateCheck, Rule: RuleUpdateCheck, Message: "must be on or off"}
	}
}

func parseOneOf(env, rule, v, def string, allowed ...string) (string, *FieldError) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return def, nil
	}
	for _, a := range allowed {
		if v == a {
			return v, nil
		}
	}
	return "", &FieldError{Env: env, Rule: rule, Message: "must be one of " + strings.Join(allowed, ", ")}
}

func parseUpdateWindow(v string) (string, *FieldError) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	m := updateWindowPattern.FindStringSubmatch(v)
	if m == nil || m[1]+m[2] == m[3]+m[4] {
		return "", &FieldError{Env: EnvUpdateWindow, Rule: RuleUpdateWindow, Message: "must look like 02:00-04:00 (UTC) with different start and end"}
	}
	return v, nil
}
