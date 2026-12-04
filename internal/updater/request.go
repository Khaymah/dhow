package updater

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	MaxRequestBytes = 4 << 10
	RequestSchema   = 1
	ReasonPolicy    = "policy"
	ReasonUser      = "user"
	ReasonRollback  = "rollback"
)

var (
	requestIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	reasons          = []string{ReasonPolicy, ReasonUser, ReasonRollback}
)

type Request struct {
	Schema    int       `json:"Schema"`
	RequestId string    `json:"RequestId"`
	Version   string    `json:"Version"`
	Reason    string    `json:"Reason"`
	NotBefore time.Time `json:"NotBefore,omitzero"`
	NotAfter  time.Time `json:"NotAfter,omitzero"`
}

func ParseRequest(data []byte) (Request, error) {
	if len(data) > MaxRequestBytes {
		return Request{}, fmt.Errorf("%w: %d bytes", ErrTooLarge, len(data))
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var req Request
	if err := dec.Decode(&req); err != nil {
		return Request{}, fmt.Errorf("%w: %w", ErrRequestInvalid, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Request{}, fmt.Errorf("%w: data after the request object", ErrRequestInvalid)
	}
	if err := req.validate(); err != nil {
		return Request{}, fmt.Errorf("%w: %w", ErrRequestInvalid, err)
	}
	if !sameFields(data, req) {
		return Request{}, fmt.Errorf("%w: a field name has the wrong case, or a field is missing", ErrRequestInvalid)
	}
	return req, nil
}

func sameFields(data []byte, req Request) bool {
	again, err := json.Marshal(req)
	if err != nil {
		return false
	}
	var left, right map[string]any
	if json.Unmarshal(data, &left) != nil || json.Unmarshal(again, &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

func (r Request) validate() error {
	switch {
	case r.Schema != RequestSchema:
		return fmt.Errorf("the field Schema must be %d", RequestSchema)
	case !requestIDPattern.MatchString(r.RequestId):
		return errors.New("the field RequestId is not a lower case UUID")
	case !slices.Contains(reasons, r.Reason):
		return errors.New("the field Reason is not policy, user or rollback")
	case !r.NotBefore.IsZero() && r.NotBefore.Location() != time.UTC, !r.NotAfter.IsZero() && r.NotAfter.Location() != time.UTC:
		return errors.New("a time is not in UTC")
	case !r.NotBefore.IsZero() && !r.NotAfter.IsZero() && !r.NotAfter.After(r.NotBefore):
		return errors.New("NotAfter is not after NotBefore")
	}
	if _, err := updatefeed.CompareVersions(r.Version, r.Version); err != nil {
		return errors.New("the field Version is not a semantic version")
	}
	return nil
}

func (r Request) window(now time.Time) error {
	if !r.NotBefore.IsZero() && now.Before(r.NotBefore) {
		return fail(CodeWindowNotOpen, "the request waits until %s", r.NotBefore.Format(time.RFC3339))
	}
	if !r.NotAfter.IsZero() && now.After(r.NotAfter) {
		return fail(CodeWindowClosed, "the request expired at %s", r.NotAfter.Format(time.RFC3339))
	}
	return nil
}
