package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	engine "github.com/Khaymah/dhow/internal/installer"
)

const (
	SourceEnv      = "env"
	SourceDatabase = "database"
	SourceDefault  = "default"

	CheckBackupAge       = "backupAge"
	CheckUpdateUnits     = "updateUnits"
	CheckUpdateHelper    = "updateHelper"
	CheckUpdateAttention = "updateAttention"
	CheckHostUnit        = "unit"
	CheckHostPermissions = "permissions"
	CheckSettingPrefix   = "setting."
	CheckProviders       = "providers"

	HostFactsSchema = 1
	HostFactsFile   = "host.json"

	BackupAgeWarn      = 48 * time.Hour
	HostFactsMaxAge    = 3 * time.Hour
	maxHostFactsBytes  = 16 << 10
	maxUnitsOff        = 8
	backupStampLayout  = "20060102T150405Z"
	hoursPerDay        = 24
	backupFutureSlack  = 5 * time.Minute
	maxStatusFileBytes = 64 << 10
	rootUID            = 0
	statusFileName     = "status.json"
	resultAttention    = "NEEDS_ATTENTION"
)

var (
	ErrHostFacts = errors.New("the host facts are not valid")

	backupStampRe = regexp.MustCompile(`^dhow-backup-[A-Za-z0-9._-]+-(\d{8}T\d{6}Z)\.dhowbak$`)
	unitNameRe    = regexp.MustCompile(`^[a-z][a-z-]{0,39}\.(service|timer|path)$`)

	hostUnits = []struct {
		Name     string
		Path     string
		Optional bool
	}{
		{UpdateServiceName + ".path", UpdatePathPath, false},
		{UpdateServiceName + ".timer", UpdateTimerPath, false},
		{UpdateRecoverName + ".service", UpdateRecoverPath, false},
		{BackupServiceName + ".timer", BackupTimerPath, true},
	}

	nativePermChecks = []permCheck{
		{BinaryPath, modeRootExec.Perm},
		{ConfigDir, modeRootDir.Perm},
		{CredentialsDir, modeRootDir.Perm},
		{SecretKeyPath, modeRootPrivate.Perm},
		{DatabaseURLPath, modeRootPrivate.Perm},
		{KeyringPath, modeRootPrivate.Perm},
		{BackupKeyPath, modeRootPrivate.Perm},
		{EnvFilePath, modeRootPrivate.Perm},
		{AnswersPath, modeRootPrivate.Perm},
		{UnitPath, modeRootPublic.Perm},
	}
)

type HostFacts struct {
	Schema           int       `json:"Schema"`
	CheckedAt        time.Time `json:"CheckedAt"`
	BackupNewestAt   time.Time `json:"BackupNewestAt,omitzero"`
	UnitsOff         []string  `json:"UnitsOff"`
	UnitDrift        bool      `json:"UnitDrift"`
	WrongPermissions int       `json:"WrongPermissions"`
	UpdateAttention  bool      `json:"UpdateAttention"`
}

type CodedFinding struct {
	Code    string
	Finding Finding
}

func CollectHostFacts(ctx context.Context, sys System, now time.Time) HostFacts {
	f := HostFacts{Schema: HostFactsSchema, CheckedAt: now.UTC().Truncate(time.Second), UnitsOff: []string{}}
	f.BackupNewestAt = newestBackup(sys, now)
	for _, u := range hostUnits {
		if u.Optional && !exists(sys, u.Path) {
			continue
		}
		if !succeeds(ctx, sys, Cmd("systemctl", "is-enabled", "--quiet", u.Name)) {
			f.UnitsOff = append(f.UnitsOff, u.Name)
		}
	}
	current, err := sys.ReadFile(UnitPath)
	f.UnitDrift = err != nil || !bytes.Equal(current, UnitFile)
	f.WrongPermissions = len(wrongPermissions(sys, nativePermChecks))
	f.UpdateAttention = updateNeedsAttention(sys, UpdateRequestDir+"/"+statusFileName, rootUID)
	return f
}

func newestBackup(sys System, now time.Time) time.Time {
	var newest time.Time
	for _, dir := range []string{BackupDir, BackupDir + "/pre-update"} {
		paths, err := sys.Glob(dir + "/dhow-backup-*.dhowbak")
		if err != nil {
			continue
		}
		for _, p := range paths {
			m := backupStampRe.FindStringSubmatch(p[strings.LastIndex(p, "/")+1:])
			if m == nil {
				continue
			}
			if at, err := time.Parse(backupStampLayout, m[1]); err == nil && at.After(newest) && !at.After(now.Add(backupFutureSlack)) {
				newest = at
			}
		}
	}
	return newest
}

func updateNeedsAttention(sys System, path string, owner int) bool {
	safe, ok := sys.(engine.LinkSafe)
	if !ok {
		return false
	}
	data, info, err := safe.ReadFileNoFollow(path, maxStatusFileBytes)
	if err != nil || info.UID != owner {
		return false
	}
	var st struct{ Result string }
	return json.Unmarshal(data, &st) == nil && st.Result == resultAttention
}

func wrongPermissions(sys System, checks []permCheck) []permCheck {
	var wrong []permCheck
	for _, c := range checks {
		info, err := sys.Stat(c.Path)
		if err != nil {
			continue
		}
		if info.Mode.Perm() != c.Perm || info.UID != 0 || info.GID != 0 {
			wrong = append(wrong, c)
		}
	}
	return wrong
}

func ParseHostFacts(data []byte) (HostFacts, error) {
	if len(data) > maxHostFactsBytes {
		return HostFacts{}, fmt.Errorf("%w: too large", ErrHostFacts)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f HostFacts
	if err := dec.Decode(&f); err != nil {
		return HostFacts{}, fmt.Errorf("%w: %w", ErrHostFacts, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return HostFacts{}, fmt.Errorf("%w: data after the document", ErrHostFacts)
	}
	if f.Schema != HostFactsSchema || f.CheckedAt.IsZero() || f.WrongPermissions < 0 || len(f.UnitsOff) > maxUnitsOff {
		return HostFacts{}, fmt.Errorf("%w: schema, time or counts", ErrHostFacts)
	}
	for _, u := range f.UnitsOff {
		if !unitNameRe.MatchString(u) {
			return HostFacts{}, fmt.Errorf("%w: a unit name", ErrHostFacts)
		}
	}
	return f, nil
}

func BackupAgeFinding(m Messages, newest, now time.Time) Finding {
	if newest.IsZero() {
		return Finding{Severity: SeverityInfo, Title: m.T(KeyCheckBackupNone), Advice: m.T(KeyAdviceBackupNone)}
	}
	age := max(now.Sub(newest), 0)
	title := m.T(KeyCheckBackupAge, int(age/time.Hour))
	if age >= BackupAgeWarn {
		return Finding{Severity: SeverityWarn, Title: title, Advice: m.T(KeyAdviceBackupAge)}
	}
	return ok(title)
}

func HostFindings(m Messages, f HostFacts, now time.Time) []CodedFinding {
	out := []CodedFinding{{CheckBackupAge, BackupAgeFinding(m, f.BackupNewestAt, now)}}
	if len(f.UnitsOff) > 0 {
		out = append(out, CodedFinding{CheckUpdateUnits, Finding{
			Severity: SeverityWarn, Title: m.T(KeyCheckHostUnitsOff, strings.Join(f.UnitsOff, ", ")), Advice: m.T(KeyAdviceHostUnits),
		}})
	} else {
		out = append(out, CodedFinding{CheckUpdateUnits, ok(m.T(KeyCheckHostUnits))})
	}
	if f.UpdateAttention {
		out = append(out, CodedFinding{CheckUpdateAttention, Finding{
			Severity: SeverityFail, Title: m.T(KeyCheckUpdateAttention), Advice: m.T(KeyAdviceUpdateAttention),
		}})
	}
	return append(out, hostFileFindings(m, f)...)
}

func hostFileFindings(m Messages, f HostFacts) []CodedFinding {
	unit := ok(m.T(KeyCheckUnit))
	if f.UnitDrift {
		unit = Finding{Severity: SeverityWarn, Title: m.T(KeyCheckUnit), Advice: m.T(KeyAdviceFixDoctor)}
	}
	perms := ok(m.T(KeyCheckPermissions))
	if f.WrongPermissions > 0 {
		perms = Finding{Severity: SeverityFail, Title: m.T(KeyCheckPermissions), Advice: m.T(KeyAdviceFixDoctor)}
	}
	return []CodedFinding{{CheckHostUnit, unit}, {CheckHostPermissions, perms}}
}

func HostReportFinding(m Messages, f HostFacts, found bool, now time.Time) Finding {
	title := m.T(KeyCheckUpdateHelper)
	if !HostFactsFresh(f, found, now) {
		return Finding{Severity: SeverityWarn, Title: title, Advice: m.T(KeyAdviceUpdateHelper)}
	}
	return ok(title)
}

func HostFactsFresh(f HostFacts, found bool, now time.Time) bool {
	return found && now.Sub(f.CheckedAt) <= HostFactsMaxAge
}

func sourceKey(source string) Key {
	switch source {
	case SourceEnv:
		return KeySourceEnv
	case SourceDatabase:
		return KeySourceDatabase
	case SourceDefault:
		return KeySourceDefault
	default:
		return KeySourceUnknown
	}
}

func SettingSourceFinding(m Messages, env, source string) Finding {
	return Finding{Severity: SeverityInfo, Title: m.T(KeyCheckSetting, env, m.T(sourceKey(source)))}
}

func ProvidersSourceFinding(m Messages, count int, source string) Finding {
	return Finding{Severity: SeverityInfo, Title: m.T(KeyCheckProviders, count, m.T(sourceKey(source)))}
}

func (d Doctor) hostFindings(ctx context.Context) []Finding {
	now := d.Sys.Now()
	var out []Finding
	for _, c := range HostFindings(d.M, CollectHostFacts(ctx, d.Sys, now), now) {
		if c.Code == CheckHostUnit || c.Code == CheckHostPermissions {
			continue
		}
		out = append(out, c.Finding)
	}
	return out
}
