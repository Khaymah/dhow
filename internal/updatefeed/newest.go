package updatefeed

import "strings"

const releaseSuffix = "/" + ReleaseTargetName

func NewestRelease(targets map[string]Target, channel string) (string, bool) {
	best := ""
	for path := range targets {
		version, ok := strings.CutPrefix(strings.TrimSuffix(path, releaseSuffix), "v")
		if !strings.HasSuffix(path, releaseSuffix) || !ok {
			continue
		}
		pre, valid := prerelease(version)
		if !valid || (channel != ChannelRC && pre != "") {
			continue
		}
		if best == "" {
			best = version
			continue
		}
		if c, err := CompareVersions(version, best); err == nil && c > 0 {
			best = version
		}
	}
	return best, best != ""
}
