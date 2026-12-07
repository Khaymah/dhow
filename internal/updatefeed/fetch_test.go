package updatefeed

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAnArchiveLargerThanTheGenericResponseCapIsReadUpToItsSignedSize(t *testing.T) {
	archive := bytes.Repeat([]byte{7}, 14<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	src := HTTPSource{Base: srv.URL + "/", Client: srv.Client()}

	doc, err := src.Fetch(t.Context(), "v1.0.1/dhow-server.tar.gz", int64(len(archive)), "")
	if err != nil {
		t.Fatalf("an archive of its signed size was refused: %v", err)
	}
	if !bytes.Equal(doc.Body, archive) {
		t.Fatal("the body changed on the way")
	}

	_, err = src.Fetch(t.Context(), "v1.0.1/dhow-server.tar.gz", int64(len(archive))-1, "")
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("one byte over the signed size: got %v", err)
	}
}

func TestTheFetchDeadlineGrowsWithTheSignedSize(t *testing.T) {
	cases := map[string]struct {
		limit int64
		want  time.Duration
	}{
		"metadata":         {limit: 64 << 10, want: RequestTimeout + time.Second},
		"a 30 MiB archive": {limit: 30 << 20, want: RequestTimeout + 480*time.Second},
		"a negative limit": {limit: -1, want: RequestTimeout},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := FetchTimeout(tc.limit); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestTheTargetsClientLeavesTheDeadlineToTheFetch(t *testing.T) {
	if got := TargetsClient(NetworkOptions{}).Timeout; got != 0 {
		t.Fatalf("a whole-request timeout of %s would cut a large archive short", got)
	}
	if got := MetadataClient(NetworkOptions{}).Timeout; got != RequestTimeout {
		t.Fatalf("metadata keeps its short timeout, got %s", got)
	}
}
