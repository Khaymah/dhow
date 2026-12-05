package updatefeed

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validRelease() Release {
	return Release{
		Version: "1.4.2", Date: "2026-12-01T10:00:00Z", Channel: ChannelStable, Kind: "patch",
		Security:     Security{Severity: "none", Advisories: []string{}},
		RequiresFrom: "1.3.0", SchemaFloor: "1.2.0",
		Artifacts: []Artifact{{Component: "server", Os: "linux", Arch: "amd64", Name: "dhow-server_1.4.2_linux_amd64.tar.gz", Sha256: strings.Repeat("a", 64), Size: 1024}},
		Image:     Image{Repository: "ghcr.io/khaymah/dhow", IndexDigest: "sha256:" + strings.Repeat("b", 64)},
		Runner:    []int{1, 2}, Spec: []int{1},
		Notes: Notes{Ar: "ar", En: "en"}, NotesPath: "releases/1.4.2",
		Actions: []Action{{Key: "action.rename", Url: "https://khaymah.github.io/dhow/releases/1.4.2.html"}},
	}
}

func encodeRelease(t testing.TB, r Release) []byte {
	t.Helper()
	data, err := json.Marshal(r)
	require.NoError(t, err)
	return data
}

func TestParseReleaseAcceptsAValidFile(t *testing.T) {
	r, err := ParseRelease(encodeRelease(t, validRelease()))
	require.NoError(t, err)
	assert.Equal(t, validRelease(), r)
}

func TestParseReleaseRefusals(t *testing.T) {
	cases := map[string]func(*Release){
		"version is not semver":     func(r *Release) { r.Version = "1.4" },
		"version has a v":           func(r *Release) { r.Version = "v1.4.2" },
		"date is not utc":           func(r *Release) { r.Date = "2026-12-01T10:00:00+02:00" },
		"channel unknown":           func(r *Release) { r.Channel = "beta" },
		"rc channel on stable":      func(r *Release) { r.Channel = ChannelRC },
		"stable channel on rc":      func(r *Release) { r.Version = "1.4.2-rc.1" },
		"kind unknown":              func(r *Release) { r.Kind = "huge" },
		"severity unknown":          func(r *Release) { r.Security.Severity = "extreme" },
		"advisory is not ghsa":      func(r *Release) { r.Security.Advisories = []string{"CVE-2026-1"} },
		"too many advisories":       func(r *Release) { r.Security.Advisories = make([]string, maxAdvisories+1) },
		"requires from has a pre":   func(r *Release) { r.RequiresFrom = "1.3.0-rc.1" },
		"no artifacts":              func(r *Release) { r.Artifacts = nil },
		"artifact path traversal":   func(r *Release) { r.Artifacts[0].Name = "../dhow.tar.gz" },
		"artifact with a slash":     func(r *Release) { r.Artifacts[0].Name = "a/b.tar.gz" },
		"artifact hash uppercase":   func(r *Release) { r.Artifacts[0].Sha256 = strings.Repeat("A", 64) },
		"artifact size zero":        func(r *Release) { r.Artifacts[0].Size = 0 },
		"artifact unknown arch":     func(r *Release) { r.Artifacts[0].Arch = "mips" },
		"artifact listed twice":     func(r *Release) { r.Artifacts = append(r.Artifacts, r.Artifacts[0]) },
		"image without a digest":    func(r *Release) { r.Image.IndexDigest = "latest" },
		"runner empty":              func(r *Release) { r.Runner = nil },
		"spec out of range":         func(r *Release) { r.Spec = []int{0} },
		"notes with html":           func(r *Release) { r.Notes.En = "<script>x</script>" },
		"notes too long":            func(r *Release) { r.Notes.Ar = strings.Repeat("a", MaxNotesBytes+1) },
		"notes with a control char": func(r *Release) { r.Notes.En = "a\x00b" },
		"notes path traversal":      func(r *Release) { r.NotesPath = "../x" },
		"action over http":          func(r *Release) { r.Actions[0].Url = "http://khaymah.github.io/dhow/x" },
		"action on another host":    func(r *Release) { r.Actions[0].Url = "https://evil.example/x" },
		"action with credentials":   func(r *Release) { r.Actions[0].Url = "https://a:b@github.com/Khaymah/dhow" },
		"action key invalid":        func(r *Release) { r.Actions[0].Key = "Not A Key" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r := validRelease()
			change(&r)
			_, err := ParseRelease(encodeRelease(t, r))
			require.Error(t, err)
			assert.Equal(t, CodeMalformed, Code(err))
		})
	}
}

func TestParseReleaseRefusesBadDocuments(t *testing.T) {
	good := string(encodeRelease(t, validRelease()))
	cases := map[string]string{
		"an unknown field":        strings.Replace(good, `{"Version"`, `{"Extra":1,"Version"`, 1),
		"trailing data":           good + ` {}`,
		"trailing garbage":        good + `x`,
		"not json":                `Version`,
		"an array":                `[]`,
		"null":                    `null`,
		"a wrong type":            strings.Replace(good, `"Contract":false`, `"Contract":"no"`, 1),
		"an empty document":       ``,
		"a lower case field name": strings.Replace(good, `"Version"`, `"version"`, 1),
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseRelease([]byte(doc))
			require.Error(t, err)
			assert.Equal(t, CodeMalformed, Code(err))
		})
	}
}

func TestParseReleaseRefusesOversizedFiles(t *testing.T) {
	_, err := ParseRelease(bytes.Repeat([]byte(" "), MaxReleaseBytes+1))
	assert.Equal(t, CodeTooLarge, Code(err))
}

func FuzzParseRelease(f *testing.F) {
	f.Add(encodeRelease(f, validRelease()))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"Version":"1.0.0"}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"Notes":{"Ar":"\u0000","En":"<b>"}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := ParseRelease(data)
		if err != nil {
			if Code(err) != CodeMalformed && Code(err) != CodeTooLarge {
				t.Fatalf("an unexpected refusal code %q", Code(err))
			}
			return
		}
		again, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		second, err := ParseRelease(again)
		if err != nil {
			t.Fatalf("an accepted release does not parse again: %v", err)
		}
		if err := second.Validate(); err != nil {
			t.Fatalf("an accepted release does not validate: %v", err)
		}
	})
}
