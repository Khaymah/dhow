package tufrepo

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Khaymah/dhow/internal/safefile"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	maxInputBytes = 64 << 10
	maxSumsBytes  = 1 << 20
	maxNotesFile  = 256 << 10
	headingPrefix = "## "
)

var (
	rcPattern    = regexp.MustCompile(`^rc\.[0-9]+$`)
	sumsLine     = regexp.MustCompile(`^([0-9a-f]{64})  ([A-Za-z0-9][A-Za-z0-9._+-]*)$`)
	ErrInputs    = errors.New("the release inputs are not valid")
	ErrArtifacts = errors.New("the release archives do not match SHA256SUMS")
)

type Inputs struct {
	Security     updatefeed.Security
	RequiresFrom string
	Contract     bool
	SchemaFloor  string
	Runner       []int
	Spec         []int
	Actions      []updatefeed.Action
}

type BuildInput struct {
	Version string
	Kind    string
	Date    time.Time
	DistDir string
	Image   updatefeed.Image
	NotesAr string
	NotesEn string
	Inputs  Inputs
}

func ReadInputs(path string) (Inputs, error) {
	defaults := Inputs{Security: updatefeed.Security{Severity: "none", Advisories: []string{}}, Runner: []int{1}, Spec: []int{1}, Actions: []updatefeed.Action{}}
	if path == "" {
		return defaults, nil
	}
	data, err := safefile.ReadRegular(path, maxInputBytes)
	if err != nil {
		return Inputs{}, fmt.Errorf("%w: %w", ErrInputs, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	in := defaults
	if err := dec.Decode(&in); err != nil {
		return Inputs{}, fmt.Errorf("%w: %w", ErrInputs, err)
	}
	return in, nil
}

func firstSection(markdown string) string {
	var body []string
	inside := false
	scanner := bufio.NewScanner(strings.NewReader(markdown))
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), " \t\r")
		if strings.HasPrefix(line, headingPrefix) {
			if inside {
				break
			}
			inside = true
			continue
		}
		if inside {
			body = append(body, line)
		}
	}
	return strings.TrimSpace(strings.Join(body, "\n"))
}

func ReadNotes(path string) (string, error) {
	data, err := safefile.ReadRegular(path, maxNotesFile)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInputs, err)
	}
	return firstSection(string(data)), nil
}

type archive struct {
	artifact updatefeed.Artifact
	path     string
}

func classify(version, name string) (component, system, arch string, ok bool) {
	patterns := []struct {
		re        *regexp.Regexp
		component string
	}{
		{regexp.MustCompile(`^dhow-(server|runner)_` + regexp.QuoteMeta(version) + `_(linux)_(amd64|arm64)\.tar\.gz$`), ""},
		{regexp.MustCompile(`^(dhow)_` + regexp.QuoteMeta(version) + `_(linux|darwin|windows)_(amd64|arm64)\.tar\.gz$`), "cli"},
		{regexp.MustCompile(`^dhow-(compose)_` + regexp.QuoteMeta(version) + `\.tar\.gz$`), "compose"},
	}
	for _, p := range patterns {
		m := p.re.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		component = p.component
		if component == "" {
			component = m[1]
		}
		system, arch = "any", "any"
		if len(m) == 4 {
			system, arch = m[2], m[3]
		}
		return component, system, arch, true
	}
	return "", "", "", false
}

func readArchives(dir, version string) ([]archive, error) {
	sums, err := safefile.ReadRegular(filepath.Join(dir, "SHA256SUMS"), maxSumsBytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrArtifacts, err)
	}
	var out []archive
	scanner := bufio.NewScanner(bytes.NewReader(sums))
	for scanner.Scan() {
		m := sumsLine.FindStringSubmatch(scanner.Text())
		if m == nil {
			return nil, fmt.Errorf("%w: a line of SHA256SUMS is not a checksum line", ErrArtifacts)
		}
		component, system, arch, ok := classify(version, m[2])
		if !ok {
			return nil, fmt.Errorf("%w: %s is not an archive the feed knows", ErrArtifacts, m[2])
		}
		path := filepath.Join(dir, m[2])
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %s is not a regular file", ErrArtifacts, m[2])
		}
		out = append(out, archive{path: path, artifact: updatefeed.Artifact{Component: component, Os: system, Arch: arch, Name: m[2], Sha256: m[1], Size: info.Size()}})
	}
	if err := scanner.Err(); err != nil || len(out) == 0 {
		return nil, fmt.Errorf("%w: SHA256SUMS lists no archives", ErrArtifacts)
	}
	return out, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // the name is a plain file name from SHA256SUMS, joined to the dist directory
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verifyArchives(archives []archive) ([]updatefeed.Artifact, error) {
	artifacts := make([]updatefeed.Artifact, 0, len(archives))
	for _, a := range archives {
		got, err := hashFile(a.path)
		if err != nil || got != a.artifact.Sha256 {
			return nil, fmt.Errorf("%w: %s does not match its checksum", ErrArtifacts, a.artifact.Name)
		}
		artifacts = append(artifacts, a.artifact)
	}
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Name < artifacts[j].Name })
	return artifacts, nil
}

func channelOf(version string) (string, error) {
	_, pre, found := strings.Cut(version, "-")
	switch {
	case !found:
		return updatefeed.ChannelStable, nil
	case rcPattern.MatchString(pre):
		return updatefeed.ChannelRC, nil
	default:
		return "", fmt.Errorf("%w: %q is neither a stable version nor an rc", ErrInputs, version)
	}
}

func BuildRelease(in BuildInput) (updatefeed.Release, error) {
	channel, err := channelOf(in.Version)
	if err != nil {
		return updatefeed.Release{}, err
	}
	archives, err := readArchives(in.DistDir, in.Version)
	if err != nil {
		return updatefeed.Release{}, err
	}
	artifacts, err := verifyArchives(archives)
	if err != nil {
		return updatefeed.Release{}, err
	}
	core, _, _ := strings.Cut(in.Version, "-")
	rel := updatefeed.Release{
		Version: in.Version, Date: in.Date.UTC().Format(time.RFC3339), Channel: channel, Kind: in.Kind,
		Security: in.Inputs.Security, RequiresFrom: in.Inputs.RequiresFrom, Contract: in.Inputs.Contract, SchemaFloor: in.Inputs.SchemaFloor,
		Artifacts: artifacts, Image: in.Image, Runner: in.Inputs.Runner, Spec: in.Inputs.Spec,
		Notes: updatefeed.Notes{Ar: in.NotesAr, En: in.NotesEn}, NotesPath: "releases/" + core, Actions: in.Inputs.Actions,
	}
	if rel.Security.Advisories == nil {
		rel.Security.Advisories = []string{}
	}
	if rel.Actions == nil {
		rel.Actions = []updatefeed.Action{}
	}
	if err := rel.Validate(); err != nil {
		return updatefeed.Release{}, fmt.Errorf("%w: %w", ErrInputs, err)
	}
	return rel, nil
}
