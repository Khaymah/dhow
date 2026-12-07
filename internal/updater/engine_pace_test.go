package updater

import (
	"slices"
	"testing"
)

func TestARequestLoopIsHeldBackBetweenRefusalsAndFeedFetches(t *testing.T) {
	w := newWorld(t)
	w.request = &Request{Schema: RequestSchema, RequestId: testRequestID, Version: oldVersion, Reason: ReasonUser}
	if err := apply(t, w); CodeOf(err) != CodeNotNewer {
		t.Fatalf("first: %v", err)
	}
	for range 5 {
		w.request = &Request{Schema: RequestSchema, RequestId: testRequestID, Version: oldVersion, Reason: ReasonUser}
		w.trace = nil
		err := apply(t, w)
		if CodeOf(err) != CodePaced || !IsDeferred(err) {
			t.Fatalf("a request right after a refusal was not held back: %v", err)
		}
		if slices.Contains(w.trace, "Source.Release") || slices.Contains(w.trace, "Store.WriteStatus(failed)") || w.request == nil {
			t.Fatalf("a held back request touched the feed or was consumed: %v", w.trace)
		}
	}
	w.now = w.now.Add(DefaultRequestGap)
	if err := apply(t, w); CodeOf(err) != CodeNotNewer {
		t.Fatalf("after the gap: %v", err)
	}
}
