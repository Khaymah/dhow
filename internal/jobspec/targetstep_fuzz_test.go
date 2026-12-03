package jobspec_test

import (
	"strings"
	"testing"

	"github.com/Khaymah/dhow/internal/jobspec"
)

func FuzzParseTargetStep(f *testing.F) {
	vars, err := jobspec.TargetEnv(stepTarget(), 0, "/run/dhow/secrets")
	if err != nil {
		f.Fatal(err)
	}
	seed := func(edit func(map[string]string)) {
		v := map[string]string{}
		for k, val := range vars {
			v[k] = val
		}
		if edit != nil {
			edit(v)
		}
		f.Add(v[jobspec.EnvTargetName], v[jobspec.EnvTargetKind], v[jobspec.EnvTargetUser], v[jobspec.EnvTargetDeployPath],
			v[jobspec.EnvTargetReleaseID], v[jobspec.EnvTargetKeepRelease], v[jobspec.EnvTargetHosts], v[jobspec.EnvTargetSettings], v[jobspec.EnvTargetKeyFile])
	}
	seed(nil)
	seed(func(v map[string]string) { v[jobspec.EnvTargetDeployPath] = "/srv/../etc" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetDeployPath] = "/srv/app\n/x" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetUser] = "deploy -o ProxyCommand=x" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetUser] = "-oProxyCommand=x" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetReleaseID] = "../1" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetKeepRelease] = "1" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetKeepRelease] = "51" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetKind] = "compose" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetHosts] = "[]" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetHosts] = v[jobspec.EnvTargetHosts] + " []" })
	seed(func(v map[string]string) { v[jobspec.EnvTargetSettings] = `{"ReloadCommand":"a\nb"}` })
	seed(func(v map[string]string) { v[jobspec.EnvTargetSettings] = `{"Shared":["../x"]}` })
	seed(func(v map[string]string) { v[jobspec.EnvTargetSettings] = `{"Unknown":1}` })
	seed(func(v map[string]string) { v[jobspec.EnvTargetKeyFile] = "relative" })
	seed(func(v map[string]string) {
		v[jobspec.EnvTargetHosts] = `[{"HostId":"x","Host":"مثال.com","Port":22,"KnownHostsLine":"x"}]`
	})
	f.Fuzz(func(t *testing.T, name, kind, user, deployPath, releaseID, keep, hosts, settings, keyFile string) {
		values := map[string]string{
			jobspec.EnvTargetName: name, jobspec.EnvTargetKind: kind, jobspec.EnvTargetUser: user, jobspec.EnvTargetDeployPath: deployPath,
			jobspec.EnvTargetReleaseID: releaseID, jobspec.EnvTargetKeepRelease: keep, jobspec.EnvTargetHosts: hosts,
			jobspec.EnvTargetSettings: settings, jobspec.EnvTargetKeyFile: keyFile,
		}
		step, err := jobspec.ParseTargetStep(func(k string) string { return values[k] })
		if err != nil {
			return
		}
		if step.Kind != jobspec.TargetKindSSH && step.Kind != jobspec.TargetKindCompose {
			t.Fatalf("an unknown kind: %q", step.Kind)
		}
		if step.KeepReleases < jobspec.MinKeepReleases || step.KeepReleases > jobspec.MaxKeepReleases {
			t.Fatalf("a keep count outside its range: %d", step.KeepReleases)
		}
		if len(step.Hosts) < 1 || len(step.Hosts) > jobspec.MaxTargetHosts || len(step.Settings.Shared) > jobspec.MaxTargetShared {
			t.Fatalf("a list outside its limit: %d hosts, %d shared", len(step.Hosts), len(step.Settings.Shared))
		}
		if !strings.HasPrefix(step.DeployPath, "/") || strings.ContainsAny(step.DeployPath, "\x00\r\n") {
			t.Fatalf("a deploy path that is not one absolute line: %q", step.DeployPath)
		}
		for _, segment := range strings.Split(step.DeployPath, "/") {
			if segment == ".." {
				t.Fatalf("a deploy path that climbs out: %q", step.DeployPath)
			}
		}
		if step.User == "" || strings.HasPrefix(step.User, "-") || strings.ContainsAny(step.User, " \t\r\n\x00'\"`$;&|<>\\") {
			t.Fatalf("a user that the shell or ssh could read as more than a name: %q", step.User)
		}
		if step.ReleaseID == "" || strings.ContainsAny(step.ReleaseID, "/\\ \t\r\n\x00") || strings.HasPrefix(step.ReleaseID, ".") || strings.HasPrefix(step.ReleaseID, "-") {
			t.Fatalf("a release id that is more than one name: %q", step.ReleaseID)
		}
		if !strings.HasPrefix(step.KeyFile, "/") {
			t.Fatalf("a key file that is not absolute: %q", step.KeyFile)
		}
		for _, h := range []string{step.Settings.ReloadCommand, step.Settings.PreSwitchCommand, step.Settings.PostSwitchCommand} {
			if strings.ContainsAny(h, "\r\n\x00") {
				t.Fatalf("a hook that spans lines: %q", h)
			}
		}
		for _, n := range step.Settings.Shared {
			if n == "" || strings.HasPrefix(n, "/") || strings.Contains(n, "..") || strings.ContainsAny(n, "\r\n\x00") {
				t.Fatalf("a shared name that leaves the shared folder: %q", n)
			}
		}
		for _, h := range step.Hosts {
			if h.Port < 1 || h.Port > 65535 {
				t.Fatalf("a port outside its range: %+v", h)
			}
			if strings.ContainsAny(h.KnownHostsLine, "\r\n\x00") || strings.ContainsAny(h.Host, "\r\n\x00 /@") || strings.HasPrefix(h.Host, "-") {
				t.Fatalf("a host or known-hosts line that is not one clean line: %+v", h)
			}
		}
	})
}
