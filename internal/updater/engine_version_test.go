package updater

import "testing"

func TestABuildWithoutAReleaseVersionStillRecoversButNeverUpdates(t *testing.T) {
	for _, version := range []string{"c880fd5", "dev", "v1.0.0-3-gabcdef0-dirty"} {
		t.Run(version, func(t *testing.T) {
			w := newWorld(t)
			w.version = version
			if err := w.engine(t, nil).Recover(t.Context(), RecoverOptions{}); err != nil {
				t.Fatalf("recover on a build without a release version: %v", err)
			}
			if w.changes != 0 {
				t.Fatalf("recover with nothing to finish changed %d things", w.changes)
			}

			w = newWorld(t)
			w.version = version
			err := w.engine(t, nil).Apply(t.Context())
			if CodeOf(err) != CodeRequestInvalid {
				t.Fatalf("apply on a build without a release version: got %v", err)
			}
			assertUntouched(t, w)
		})
	}
}
