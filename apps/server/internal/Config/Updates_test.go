package config_test

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
)

func TestUpdatesDefaultsToTheOfficialFeedWithoutAProxy(t *testing.T) {
	cfg, err := config.Load(env(valid()))
	require.NoError(t, err)
	assert.Nil(t, cfg.Updates.URL)
	assert.Nil(t, cfg.Updates.Proxy)
	assert.Empty(t, cfg.Updates.AllowedRanges(), "the official feed never needs a private address")
	assert.True(t, cfg.Settings.Get(settingspec.EnvUpdateCheck) == "")
}

func TestUpdatesMirrorAndProxyOpenOnlyThePrivateRanges(t *testing.T) {
	m := valid()
	m[config.EnvUpdateURL] = "https://mirror.corp.example/dhow/updates"
	m[config.EnvHTTPSProxy] = "https://user:pass@proxy.corp.example:3128"
	cfg, err := config.Load(env(m))
	require.NoError(t, err)
	assert.Equal(t, "https://mirror.corp.example/dhow/updates/", cfg.Updates.URL.String())
	assert.Equal(t, "proxy.corp.example:3128", cfg.Updates.Proxy.Host)
	assert.NotEmpty(t, cfg.Updates.AllowedRanges())
	for _, p := range cfg.Updates.AllowedRanges() {
		assert.False(t, p.Contains(netip.MustParseAddr("127.0.0.1")) || p.Contains(netip.MustParseAddr("169.254.169.254")), p.String())
	}
}

func TestUpdatesAddressesFailClosedWithoutEchoingCredentials(t *testing.T) {
	const credential = "hunter2"
	for name, kv := range map[string][2]string{
		"plain http mirror":         {config.EnvUpdateURL, "http://mirror.example/updates/"},
		"a mirror with a password":  {config.EnvUpdateURL, "https://user:" + credential + "@mirror.example/updates/"},
		"a mirror with a query":     {config.EnvUpdateURL, "https://mirror.example/updates/?a=1"},
		"a mirror without a host":   {config.EnvUpdateURL, "https:///updates/"},
		"a socks proxy":             {config.EnvHTTPSProxy, "socks5://proxy.example:1080"},
		"a proxy with a path":       {config.EnvHTTPSProxy, "http://user:" + credential + "@proxy.example:3128/x"},
		"a proxy without a host":    {config.EnvHTTPSProxy, "http://:3128"},
		"a lower case proxy broken": {"https_proxy", "ftp://proxy.example"},
	} {
		t.Run(name, func(t *testing.T) {
			m := valid()
			m[kv[0]] = kv[1]
			_, err := config.Load(env(m))
			require.Error(t, err)
			assert.Contains(t, err.Error(), kv[0])
			assert.NotContains(t, err.Error(), credential)
		})
	}
}

func TestUpdatesDevAllowsPlainHTTPMirror(t *testing.T) {
	m := valid()
	m[config.EnvDev] = "true"
	m[config.EnvUpdateURL] = "http://localhost:8099/updates/"
	cfg, err := config.Load(env(m))
	require.NoError(t, err)
	assert.Equal(t, "http", cfg.Updates.URL.Scheme)
}
