package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

func TestAProxyWithCredentialsNeedsTLSToItself(t *testing.T) {
	const credential = "hunter2"
	for name, tc := range map[string]struct {
		value string
		ok    bool
	}{
		"http with credentials":  {"http://user:" + credential + "@proxy.example:3128", false},
		"http with only a user":  {"http://user@proxy.example:3128", false},
		"https with credentials": {"https://user:" + credential + "@proxy.example:3128", true},
		"http without any":       {"http://proxy.example:3128", true},
	} {
		t.Run(name, func(t *testing.T) {
			m := valid()
			m[config.EnvHTTPSProxy] = tc.value
			cfg, err := config.Load(env(m))
			if tc.ok {
				require.NoError(t, err)
				assert.Equal(t, "proxy.example:3128", cfg.Updates.Proxy.Host)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "https://")
			assert.NotContains(t, err.Error(), credential)
		})
	}
}
