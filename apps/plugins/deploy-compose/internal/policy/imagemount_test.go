package policy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Khaymah/dhow/apps/plugins/deploy-compose/internal/policy"
)

const assetsDigest = "ghcr.io/acme/assets@sha256:0000000000000000000000000000000000000000000000000000000000000003"

func imageMount(source string) string {
	return "    volumes:\n      - type: image\n        source: '" + source + "'\n        target: /m\n"
}

func TestAnImageMountMustBePinnedByDigest(t *testing.T) {
	for name, source := range map[string]string{
		"a tag":             "ghcr.io/acme/assets:1.2",
		"no tag":            "ghcr.io/acme/assets",
		"a short digest":    "ghcr.io/acme/assets@sha256:abc",
		"a space":           "ghcr.io/acme/assets @sha256:0000000000000000000000000000000000000000000000000000000000000003",
		"an upper case hex": "ghcr.io/acme/assets@sha256:A000000000000000000000000000000000000000000000000000000000000003",
	} {
		t.Run(name, func(t *testing.T) {
			for _, allow := range []bool{false, true} {
				_, code := check(t, compose(imageMount(source)), policy.Options{AllowUnsafe: allow})
				assert.Equal(t, policy.CodeNotPinned, code, "allow=%v", allow)
			}
		})
	}
	_, code := check(t, compose(imageMount("")), policy.Options{})
	assert.Equal(t, policy.CodeNotPinned, code)
	_, code = check(t, compose(imageMount("${A}@sha256:0000000000000000000000000000000000000000000000000000000000000003")), policy.Options{})
	assert.Equal(t, "COMPOSE_UNSAFE_INTERPOLATION", code)
}

func TestAPinnedImageMountPassesAndIsReported(t *testing.T) {
	extra := imageMount(assetsDigest) + "      - type: Image\n        source: " + assetsDigest + "\n        target: /n\n"
	res, code := check(t, compose(extra), policy.Options{})
	assert.Empty(t, code)
	assert.Equal(t, []string{assetsDigest}, res.MountImages)
}
