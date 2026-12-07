package updatefeed

import (
	"errors"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want int
	}{
		{"equal", "1.2.3", "1.2.3", 0},
		{"patch", "1.2.4", "1.2.3", 1},
		{"minor is numeric not text", "1.10.0", "1.9.9", 1},
		{"major", "1.0.0", "2.0.0", -1},
		{"a release is newer than its candidate", "1.2.0", "1.2.0-rc.1", 1},
		{"candidate numbers are numeric", "1.2.0-rc.10", "1.2.0-rc.9", 1},
		{"a number is older than a word", "1.2.0-1", "1.2.0-alpha", -1},
		{"a longer candidate is newer", "1.2.0-rc.1.1", "1.2.0-rc.1", 1},
		{"words by text", "1.2.0-beta", "1.2.0-alpha", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CompareVersions(tc.a, tc.b)
			if err != nil || got != tc.want {
				t.Fatalf("CompareVersions(%q, %q) = %d, %v; want %d", tc.a, tc.b, got, err, tc.want)
			}
		})
	}
}

func TestCompareVersionsRefusesWhatIsNotAVersion(t *testing.T) {
	for _, bad := range []string{"", "v1.2.3", "1.2", "1.2.3+build", "01.2.3", "1.2.3-", "latest", "1.0.0-rc..1", "1.0.0-.rc", "1.0.0-rc.", "1.0.0-rc.01", "1.0.0-01", "1.0.0-rc.1.00", "99999999999999999999.0.0"} {
		if _, err := CompareVersions(bad, "1.0.0"); !errors.Is(err, ErrMalformed) {
			t.Errorf("%q: got %v", bad, err)
		}
		if _, err := CompareVersions("1.0.0", bad); !errors.Is(err, ErrMalformed) {
			t.Errorf("%q on the right: got %v", bad, err)
		}
	}
}

func TestPrerelease(t *testing.T) {
	for _, good := range []string{"1.0.0-0", "1.0.0-rc.0", "1.0.0-rc.10", "1.0.0-alpha-1", "1.0.0-0a", "1.0.0-x.7.z.92"} {
		if _, ok := prerelease(good); !ok {
			t.Errorf("%q was refused", good)
		}
	}
	for _, bad := range []string{"1.0.0-", "1.0.0-rc..1", "1.0.0-01", "1.0.0-rc.01", "1.0.0-rc."} {
		if _, ok := prerelease(bad); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
}
