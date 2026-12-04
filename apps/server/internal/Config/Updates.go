package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
)

const (
	EnvUpdateURL       = "DHOW_UPDATE_URL"
	EnvHTTPSProxy      = "HTTPS_PROXY"
	EnvUpdateCheckName = "DHOW_UPDATE_CHECK"
	envHTTPSProxyLc    = "https_proxy"

	CredentialUpdateAdminURL = "dhow-update-admin-url" //nolint:gosec // The name of a systemd credential, not a credential.
	UpdateRequestDir         = "/var/lib/dhow/update"

	UpdateFeedStateSealLabel = "dhow/update-feed-state/v1"
	UpdateFeedStateMacLabel  = "dhow/update-feed-state-mac/v1"

	UpdateCheckLockKey      = int64(0x64686f772d75706b)
	UpdateCheckEvery        = 6 * time.Hour
	UpdateCheckJitter       = 30 * time.Minute
	UpdateCheckTick         = time.Minute
	UpdateCheckTimeout      = 2 * time.Minute
	UpdateFailureBackoff    = time.Hour
	UpdateFailureBackoffMax = 12 * time.Hour
	UpdateManualCooldown    = time.Minute
	UpdateStaleAfter        = 3 * 24 * time.Hour
	UpdateMailRecipients    = 10
	UpdateURLMax            = 512
	UpdateApplyPerWindow    = 5
	UpdateApplyWindow       = 10 * time.Minute
	UpdateRunningFor        = 3 * time.Hour
)

type UpdateSettings = settingspec.Updates

type Updates struct {
	URL   *url.URL
	Proxy *url.URL
}

func (u Updates) Mirror() bool { return u.URL != nil }

func (u Updates) AllowedRanges() []netip.Prefix {
	if u.URL == nil && u.Proxy == nil {
		return nil
	}
	return []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fc00::/7"),
	}
}

func LoadUpdateNetwork(getenv func(string) string) (Updates, error) {
	dev, err := parseBool(getenv(EnvDev))
	if err != nil {
		return Updates{}, fmt.Errorf("%s: %w", EnvDev, err)
	}
	out, errs := loadUpdates(getenv, dev)
	return out, errors.Join(errs...)
}

func loadUpdates(getenv func(string) string, dev bool) (Updates, []error) {
	var out Updates
	var errs []error
	if v := strings.TrimSpace(getenv(EnvUpdateURL)); v != "" {
		u, err := parseUpdateURL(v, "https", dev)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", EnvUpdateURL, err))
		}
		out.URL = u
	}
	name, v := EnvHTTPSProxy, strings.TrimSpace(getenv(EnvHTTPSProxy))
	if v == "" {
		name, v = envHTTPSProxyLc, strings.TrimSpace(getenv(envHTTPSProxyLc))
	}
	if v != "" {
		u, err := parseProxyURL(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
		out.Proxy = u
	}
	return out, errs
}

func parseUpdateURL(v, scheme string, dev bool) (*url.URL, error) {
	if len(v) > UpdateURLMax {
		return nil, errors.New("is too long")
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("must be a plain address such as https://updates.example.com/dhow/")
	}
	if u.Scheme != scheme && (!dev || u.Scheme != "http") {
		return nil, errors.New("must start with https://")
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u, nil
}

func parseProxyURL(v string) (*url.URL, error) {
	if len(v) > UpdateURLMax {
		return nil, errors.New("is too long")
	}
	u, err := url.Parse(v)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") {
		return nil, errors.New("must look like http://proxy.example.com:3128")
	}
	if u.User != nil && u.Scheme == "http" {
		return nil, errors.New("must use https:// when it carries credentials, because http:// would send them in clear text")
	}
	return u, nil
}

func UpdateAdminURLCredential(getenv func(string) string) string {
	return credentialPath(getenv(EnvCredentialsDirectory), CredentialUpdateAdminURL)
}
