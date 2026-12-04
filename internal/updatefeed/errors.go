package updatefeed

import (
	"errors"
	"fmt"
	"time"
)

const (
	CodeUnreachable      = "FEED_UNREACHABLE"
	CodeSignatureInvalid = "FEED_SIGNATURE_INVALID"
	CodeExpired          = "FEED_EXPIRED"
	CodeRollback         = "FEED_ROLLBACK"
	CodeTooLarge         = "FEED_TOO_LARGE"
	CodeMalformed        = "FEED_MALFORMED"

	maxRetryAfter = 24 * time.Hour
)

var (
	ErrUnreachable      = errors.New("the update feed could not be reached")
	ErrSignatureInvalid = errors.New("the update feed failed verification")
	ErrExpired          = errors.New("the update feed has expired")
	ErrRollback         = errors.New("the update feed went back to an older state")
	ErrTooLarge         = errors.New("a feed file is larger than its limit")
	ErrMalformed        = errors.New("a feed file is not well formed")
	ErrNotFound         = errors.New("the feed file does not exist")
)

type StatusError struct {
	Status     int
	RetryAfter time.Duration
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("the feed answered with status %d", e.Status)
}

func (e *StatusError) Unwrap() error { return ErrUnreachable }

func Code(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrSignatureInvalid):
		return CodeSignatureInvalid
	case errors.Is(err, ErrExpired):
		return CodeExpired
	case errors.Is(err, ErrRollback):
		return CodeRollback
	case errors.Is(err, ErrTooLarge):
		return CodeTooLarge
	case errors.Is(err, ErrMalformed):
		return CodeMalformed
	default:
		return CodeUnreachable
	}
}

func RetryAfter(err error) time.Duration {
	var status *StatusError
	if !errors.As(err, &status) {
		return 0
	}
	return min(max(status.RetryAfter, 0), maxRetryAfter)
}
