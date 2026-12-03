package policy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Khaymah/dhow/apps/plugins/deploy-compose/internal/policy"
)

func TestNetworkModeIsAbsentOrNoneAndNetworksAreAttachedWithNetworks(t *testing.T) {
	for _, mode := range []string{"bridge", "default", "other_default", "myproject_net", "''"} {
		for _, allow := range []bool{false, true} {
			_, code := check(t, compose("    network_mode: "+mode+"\n"), policy.Options{AllowUnsafe: allow})
			assert.Equal(t, "COMPOSE_UNSAFE_NETWORK_MODE", code, "%s allow=%v", mode, allow)
		}
	}
	_, code := check(t, compose("    network_mode: none\n"), policy.Options{})
	assert.Empty(t, code)
	_, code = check(t, compose("    networks: [back]\nnetworks:\n  back: {}\n"), policy.Options{})
	assert.Empty(t, code)
}

func TestATagThatIsNotACoreYamlTagIsRefused(t *testing.T) {
	for name, raw := range map[string]string{
		"reset":         "services:\n  web:\n    image: " + webDigest + "\n    ports: !reset []\n",
		"override":      "services:\n  web:\n    image: " + webDigest + "\n    ports: !override ['1:1']\n",
		"a custom tag":  "services:\n  web:\n    image: " + webDigest + "\n    command: !x run\n",
		"a tagged key":  "services:\n  web:\n    image: " + webDigest + "\n    !k labels: {}\n",
		"a top level":   "!top\nservices:\n  web:\n    image: " + webDigest + "\n",
		"in a sequence": "services:\n  web:\n    image: " + webDigest + "\n    expose: [!y '80']\n",
	} {
		t.Run(name, func(t *testing.T) {
			for _, allow := range []bool{false, true} {
				_, code := check(t, []byte(raw), policy.Options{AllowUnsafe: allow})
				assert.Equal(t, policy.CodeInvalid, code, "allow=%v", allow)
			}
		})
	}
	_, code := check(t, []byte("services:\n  web:\n    image: "+webDigest+"\n    expose: [!!str '80']\n    init: !!bool true\n"), policy.Options{})
	assert.Empty(t, code, "core tags are fine")
}

func TestATopLevelNameIsAbsentOrTheProjectName(t *testing.T) {
	opt := policy.Options{Project: "shop"}
	_, code := check(t, compose("name: shop\n"), opt)
	assert.Empty(t, code)
	for _, name := range []string{"other", "shop-2", "''", "${P}", "Shop"} {
		for _, allow := range []bool{false, true} {
			o := opt
			o.AllowUnsafe = allow
			_, code = check(t, compose("name: "+name+"\n"), o)
			assert.Contains(t, []string{"COMPOSE_UNSAFE_PROJECT_NAME", "COMPOSE_UNSAFE_INTERPOLATION"}, code, "%s allow=%v", name, allow)
		}
	}
	_, code = check(t, compose("name: shop\n"), policy.Options{})
	assert.Equal(t, "COMPOSE_UNSAFE_PROJECT_NAME", code, "without a project name nothing is equal")
}

func TestARelativePathThatLeavesTheReleaseIsRefusedEvenWhenUnsafeIsOpen(t *testing.T) {
	for _, source := range []string{"..", "../", "../x", "./a/../../x", "a/../.."} {
		for _, allow := range []bool{false, true} {
			_, code := check(t, compose("    volumes:\n      - source: "+source+"\n        target: /c\n"), policy.Options{AllowUnsafe: allow})
			assert.Equal(t, "COMPOSE_UNSAFE_BIND_RELEASE", code, "%s allow=%v", source, allow)
		}
	}
}

func TestABindWithoutASourceIsInvalidEvenWhenUnsafeIsOpen(t *testing.T) {
	for _, extra := range []string{
		"    volumes:\n      - type: bind\n        target: /c\n",
		"    volumes:\n      - type: Bind\n",
		"    env_file: ''\n",
	} {
		for _, allow := range []bool{false, true} {
			_, code := check(t, compose(extra), policy.Options{AllowUnsafe: allow})
			assert.Equal(t, policy.CodeInvalid, code, "%q allow=%v", extra, allow)
		}
	}
}

func TestLabelsMayNotUseTheDockerPrefix(t *testing.T) {
	for name, extra := range map[string]string{
		"a service map":    "    labels:\n      com.docker.compose.project: other\n",
		"a service list":   "    labels:\n      - com.docker.compose.project=other\n",
		"a capital letter": "    labels:\n      Com.Docker.compose.service: x\n",
		"a network":        "networks:\n  n:\n    labels:\n      com.docker.x: y\n",
		"a volume":         "volumes:\n  v:\n    labels:\n      com.docker.compose.volume: y\n",
	} {
		t.Run(name, func(t *testing.T) {
			for _, allow := range []bool{false, true} {
				_, code := check(t, compose(extra), policy.Options{AllowUnsafe: allow})
				assert.Equal(t, "COMPOSE_UNSAFE_LABEL", code, "allow=%v", allow)
			}
		})
	}
	_, code := check(t, compose("    labels:\n      com.example.a: b\n      traefik.enable: 'true'\n"), policy.Options{})
	assert.Empty(t, code)
}

func TestLabelKeysThatInterpolateCannotReachTheDockerPrefix(t *testing.T) {
	for name, extra := range map[string]string{
		"a list key with a default":    "    labels:\n      - ${P:-com.docker}.compose.project=other\n",
		"a list key that is a name":    "    labels:\n      - ${P}.compose.project=other\n",
		"a whole list item":            "    labels:\n      - ${L}\n",
		"a list key after an equals":   "    labels:\n      - ${P:-a=b}.x=1\n",
		"a map key":                    "    labels:\n      \"${P}.compose.project\": other\n",
		"a map key with a default":     "    labels:\n      \"${P:-com.docker}.x\": other\n",
		"a list key of a second place": "    labels:\n      - ok=1\n      - $P.compose.project=other\n",
	} {
		t.Run(name, func(t *testing.T) {
			for _, allow := range []bool{false, true} {
				_, code := check(t, compose(extra), policy.Options{AllowUnsafe: allow})
				assert.Equal(t, "COMPOSE_UNSAFE_LABEL", code, "allow=%v", allow)
			}
		})
	}
	for name, extra := range map[string]string{
		"a value that interpolates":  "    labels:\n      - traefik.rule=Host(${HOST})\n      - a=${B:-c}\n",
		"a map value":                "    labels:\n      a.b: ${B}\n",
		"an escaped dollar in a key": "    labels:\n      - a$$b=1\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, code := check(t, compose(extra), policy.Options{})
			assert.Empty(t, code)
		})
	}
}

func TestLabelsMayNotUseTheNamespaceOfTheOwnerLabel(t *testing.T) {
	for name, extra := range map[string]string{
		"the owner key in a map":       "    labels:\n      io.dhow.target: 0190a1b2-0000-7000-8000-000000000009\n",
		"the owner key in a list":      "    labels:\n      - io.dhow.target=0190a1b2-0000-7000-8000-000000000009\n",
		"another key of the namespace": "    labels:\n      io.dhow.anything: x\n",
		"capital letters":              "    labels:\n      IO.Dhow.Target: x\n",
		"a network":                    "networks:\n  n:\n    labels:\n      io.dhow.target: y\n",
		"a volume":                     "volumes:\n  v:\n    labels:\n      - io.dhow.target=y\n",
	} {
		t.Run(name, func(t *testing.T) {
			for _, allow := range []bool{false, true} {
				_, code := check(t, compose(extra), policy.Options{AllowUnsafe: allow})
				assert.Equal(t, "COMPOSE_UNSAFE_LABEL", code, "allow=%v", allow)
			}
		})
	}
	_, code := check(t, compose("    labels:\n      io.dhowx.a: b\n      com.example.dhow: c\n"), policy.Options{})
	assert.Empty(t, code)
}

func TestReservedLabelsAreFoundInBothForms(t *testing.T) {
	assert.True(t, policy.ReservedLabels(map[string]any{"com.docker.compose.project": "x"}))
	assert.True(t, policy.ReservedLabels([]any{"a=b", " COM.DOCKER.x=y"}))
	assert.False(t, policy.ReservedLabels(map[string]any{"com.example": "x"}))
	assert.False(t, policy.ReservedLabels([]any{"com.dockerx=y", 3}))
	assert.False(t, policy.ReservedLabels(nil))
}

func TestBindOptionsOfTheLongFormNeedTheAdministratorOption(t *testing.T) {
	long := func(opts string) string {
		return "    volumes:\n      - type: bind\n        source: ./c\n        target: /c\n        read_only: true\n        bind:\n" + opts
	}
	for name, opts := range map[string]string{
		"propagation":      "          propagation: rshared\n",
		"selinux":          "          selinux: z\n",
		"recursive":        "          recursive: writable\n",
		"create_host_path": "          create_host_path: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, code := check(t, compose(long(opts)), policy.Options{})
			assert.Equal(t, "COMPOSE_UNSAFE_BIND_OPTIONS", code)
			_, code = check(t, compose(long(opts)), policy.Options{AllowUnsafe: true})
			assert.Empty(t, code)
		})
	}
	_, code := check(t, compose(long("          create_host_path: false\n")), policy.Options{})
	assert.Empty(t, code)
	_, code = check(t, compose(long("          create_host_path: 'false'\n")), policy.Options{})
	assert.Equal(t, policy.CodeInvalid, code)
}
