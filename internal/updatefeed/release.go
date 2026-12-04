package updatefeed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxReleaseBytes = 64 << 10
	MaxNotesBytes   = 2 << 10
	maxArtifacts    = 64
	maxAdvisories   = 32
	maxActions      = 16
	maxProtocols    = 16
	maxProtocol     = 1000
	maxArtifactSize = 4 << 30
	maxActionKey    = 64
	maxNotesPath    = 128
	maxArtifactName = 128

	ChannelStable = "stable"
	ChannelRC     = "rc"
)

var (
	versionPattern  = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z][0-9A-Za-z.-]{0,63}))?$`)
	advisoryPattern = regexp.MustCompile(`^GHSA(-[23456789cfghjmpqrvwx]{4}){3}$`)
	sha256Pattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	digestPattern   = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	namePattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	repoPattern     = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?/[a-z0-9._/-]+$`)
	actionPattern   = regexp.MustCompile(`^[a-z][a-z0-9.]*$`)
	pathPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9/._-]*$`)

	severities = []string{"none", "low", "moderate", "high", "critical"}
	kinds      = []string{"patch", "minor", "major", "initial"}
	components = []string{"server", "runner", "cli", "compose"}
	systems    = []string{"linux", "darwin", "windows", "any"}
	arches     = []string{"amd64", "arm64", "any"}
	actionHost = []string{"khaymah.github.io", "github.com"}
)

type Security struct {
	Severity   string
	Advisories []string
}

type Artifact struct {
	Component string
	Os        string
	Arch      string
	Name      string
	Sha256    string
	Size      int64
}

type Image struct {
	Repository  string
	IndexDigest string
}

type Notes struct {
	Ar string
	En string
}

type Action struct {
	Key string
	Url string
}

type Release struct {
	Version      string
	Date         string
	Channel      string
	Kind         string
	Security     Security
	RequiresFrom string
	Contract     bool
	SchemaFloor  string
	Artifacts    []Artifact
	Image        Image
	Runner       []int
	Spec         []int
	Notes        Notes
	NotesPath    string
	Actions      []Action
}

func ParseRelease(data []byte) (Release, error) {
	if len(data) > MaxReleaseBytes {
		return Release{}, fmt.Errorf("%w: the release file is %d bytes", ErrTooLarge, len(data))
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var rel Release
	if err := dec.Decode(&rel); err != nil {
		return Release{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Release{}, fmt.Errorf("%w: data after the release object", ErrMalformed)
	}
	if err := rel.Validate(); err != nil {
		return Release{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if !exactFields(data, rel) {
		return Release{}, fmt.Errorf("%w: a field name has the wrong case, or a field is missing", ErrMalformed)
	}
	return rel, nil
}

func exactFields(data []byte, rel Release) bool {
	again, err := json.Marshal(rel)
	if err != nil {
		return false
	}
	var left, right any
	if json.Unmarshal(data, &left) != nil || json.Unmarshal(again, &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

func (r Release) Validate() error {
	checks := []func() error{r.checkIdentity, r.checkSecurity, r.checkUpgrade, r.checkArtifacts, r.checkImage, r.checkProtocols, r.checkNotes, r.checkActions}
	for _, check := range checks {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func prerelease(version string) (string, bool) {
	if _, ok := splitVersion(version); !ok {
		return "", false
	}
	return versionPattern.FindStringSubmatch(version)[4], true
}

func (r Release) checkIdentity() error {
	pre, ok := prerelease(r.Version)
	if !ok {
		return fmt.Errorf("the field Version %q is not a semantic version", r.Version)
	}
	if _, err := time.Parse(time.RFC3339, r.Date); err != nil || !strings.HasSuffix(r.Date, "Z") {
		return fmt.Errorf("the field Date %q is not an RFC 3339 time in UTC", r.Date)
	}
	if r.Channel != ChannelStable && r.Channel != ChannelRC {
		return fmt.Errorf("the field Channel %q is not stable or rc", r.Channel)
	}
	if (r.Channel == ChannelStable) != (pre == "") {
		return fmt.Errorf("the field Channel %q does not match Version %q", r.Channel, r.Version)
	}
	if !slices.Contains(kinds, r.Kind) {
		return fmt.Errorf("the field Kind %q is not known", r.Kind)
	}
	return nil
}

func (r Release) checkSecurity() error {
	if !slices.Contains(severities, r.Security.Severity) {
		return fmt.Errorf("the field Security.Severity %q is not known", r.Security.Severity)
	}
	if len(r.Security.Advisories) > maxAdvisories {
		return fmt.Errorf("the field Security.Advisories has more than %d entries", maxAdvisories)
	}
	for _, id := range r.Security.Advisories {
		if !advisoryPattern.MatchString(id) {
			return fmt.Errorf("the field Security.Advisories has an entry that is not a GHSA id")
		}
	}
	return nil
}

func (r Release) checkUpgrade() error {
	for name, value := range map[string]string{"RequiresFrom": r.RequiresFrom, "SchemaFloor": r.SchemaFloor} {
		if value == "" {
			continue
		}
		if pre, ok := prerelease(value); !ok || pre != "" {
			return fmt.Errorf("the field %s %q is not a stable version", name, value)
		}
	}
	return nil
}

func (r Release) checkArtifacts() error {
	if len(r.Artifacts) == 0 || len(r.Artifacts) > maxArtifacts {
		return fmt.Errorf("the field Artifacts must hold between 1 and %d entries", maxArtifacts)
	}
	seen := make(map[string]bool, len(r.Artifacts))
	for _, a := range r.Artifacts {
		if !slices.Contains(components, a.Component) || !slices.Contains(systems, a.Os) || !slices.Contains(arches, a.Arch) {
			return fmt.Errorf("an artifact has an unknown component, system or architecture")
		}
		if len(a.Name) > maxArtifactName || !namePattern.MatchString(a.Name) || strings.Contains(a.Name, "..") {
			return fmt.Errorf("an artifact has an invalid name")
		}
		if !sha256Pattern.MatchString(a.Sha256) || a.Size < 1 || a.Size > maxArtifactSize {
			return fmt.Errorf("artifact %s has an invalid hash or size", a.Name)
		}
		if seen[a.Name] {
			return fmt.Errorf("artifact %s is listed twice", a.Name)
		}
		seen[a.Name] = true
	}
	return nil
}

func (r Release) checkImage() error {
	if !repoPattern.MatchString(r.Image.Repository) || !digestPattern.MatchString(r.Image.IndexDigest) {
		return fmt.Errorf("the field Image needs a repository and a sha256 index digest")
	}
	return nil
}

func protocols(name string, list []int) error {
	if len(list) == 0 || len(list) > maxProtocols {
		return fmt.Errorf("the field %s must hold between 1 and %d numbers", name, maxProtocols)
	}
	for _, n := range list {
		if n < 1 || n > maxProtocol {
			return fmt.Errorf("the field %s holds a number outside 1 to %d", name, maxProtocol)
		}
	}
	return nil
}

func (r Release) checkProtocols() error {
	if err := protocols("Runner", r.Runner); err != nil {
		return err
	}
	return protocols("Spec", r.Spec)
}

func plainText(name, text string) error {
	if len(text) > MaxNotesBytes || !utf8.ValidString(text) {
		return fmt.Errorf("the field %s must be valid text up to %d bytes", name, MaxNotesBytes)
	}
	for _, c := range text {
		if c == '<' || c == '>' || (unicode.IsControl(c) && c != '\n' && c != '\t') {
			return fmt.Errorf("the field %s must be plain text without HTML or control characters", name)
		}
	}
	return nil
}

func (r Release) checkNotes() error {
	if err := plainText("Notes.Ar", r.Notes.Ar); err != nil {
		return err
	}
	if err := plainText("Notes.En", r.Notes.En); err != nil {
		return err
	}
	if len(r.NotesPath) > maxNotesPath || !pathPattern.MatchString(r.NotesPath) || strings.Contains(r.NotesPath, "..") {
		return fmt.Errorf("the field NotesPath is not a documentation path")
	}
	return nil
}

func (r Release) checkActions() error {
	if len(r.Actions) > maxActions {
		return fmt.Errorf("the field Actions has more than %d entries", maxActions)
	}
	for _, a := range r.Actions {
		if len(a.Key) > maxActionKey || !actionPattern.MatchString(a.Key) {
			return fmt.Errorf("an action has an invalid key")
		}
		u, err := url.Parse(a.Url)
		if err != nil || u.Scheme != "https" || !slices.Contains(actionHost, u.Host) || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("action %s needs an https link on %s", a.Key, strings.Join(actionHost, " or "))
		}
	}
	return nil
}
