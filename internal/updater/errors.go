package updater

import (
	"errors"
	"fmt"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	CodeRequestInvalid     = "UPDATE_REQUEST_INVALID"
	CodeNotNewer           = "UPDATE_NOT_NEWER"
	CodeNotInFeed          = "UPDATE_NOT_IN_FEED"
	CodeBusy               = "UPDATE_BUSY"
	CodeWindowNotOpen      = "UPDATE_WINDOW_NOT_OPEN"
	CodeWindowClosed       = "UPDATE_WINDOW_CLOSED"
	CodeFailedBefore       = "UPDATE_FAILED_BEFORE"
	CodeNoArtifact         = "UPDATE_NO_ARTIFACT"
	CodeArtifactBad        = "UPDATE_ARTIFACT_INVALID"
	CodePreflightSpace     = "PREFLIGHT_SPACE"
	CodePreflightPostgres  = "PREFLIGHT_POSTGRES"
	CodePreflightFloor     = "PREFLIGHT_FLOOR"
	CodePreflightMigrate   = "PREFLIGHT_MIGRATE"
	CodeBackupFailed       = "BACKUP_FAILED"
	CodeSwapFailed         = "SWAP_FAILED"
	CodeHealthFailed       = "HEALTH_FAILED"
	CodeInterrupted        = "UPDATE_INTERRUPTED"
	CodeRollbackNotAllowed = "ROLLBACK_NOT_ALLOWED"
	CodeConfirmRequired    = "ROLLBACK_CONFIRM_REQUIRED"
	CodeNeedsAttention     = "NEEDS_ATTENTION"
	CodeInternal           = "UPDATE_INTERNAL"
)

var (
	ErrBusy           = errors.New("another update is running")
	ErrSymlink        = errors.New("the request is a symbolic link")
	ErrNotRegular     = errors.New("the request is not a regular file")
	ErrWrongOwner     = errors.New("the request is not owned by the expected user")
	ErrWritableByAll  = errors.New("the request can be written by users other than its owner")
	ErrTooLarge       = errors.New("the request is larger than its limit")
	ErrRequestInvalid = errors.New("the request does not match the schema")
	ErrNotInFeed      = errors.New("the signed feed has no such release")
	ErrNeedsAttention = errors.New("the update needs attention: dhow is stopped and must be repaired by hand")
)

type Failure struct {
	Code string
	Err  error
}

func (f *Failure) Error() string { return f.Code + ": " + f.Err.Error() }

func (f *Failure) Unwrap() error { return f.Err }

func fail(code string, format string, args ...any) error {
	return &Failure{Code: code, Err: fmt.Errorf(format, args...)}
}

func failWith(code string, err error) error {
	var existing *Failure
	if errors.As(err, &existing) {
		return err
	}
	return &Failure{Code: code, Err: err}
}

func CodeOf(err error) string {
	var failure *Failure
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrNeedsAttention):
		return CodeNeedsAttention
	case errors.As(err, &failure):
		return failure.Code
	case errors.Is(err, ErrBusy):
		return CodeBusy
	case errors.Is(err, ErrNotInFeed):
		return CodeNotInFeed
	case isRequestFileError(err):
		return CodeRequestInvalid
	case errors.Is(err, updatefeed.ErrSignatureInvalid), errors.Is(err, updatefeed.ErrExpired), errors.Is(err, updatefeed.ErrRollback),
		errors.Is(err, updatefeed.ErrTooLarge), errors.Is(err, updatefeed.ErrMalformed), errors.Is(err, updatefeed.ErrUnreachable):
		return updatefeed.Code(err)
	}
	return CodeInternal
}

func isRequestFileError(err error) bool {
	for _, target := range []error{ErrSymlink, ErrNotRegular, ErrWrongOwner, ErrWritableByAll, ErrTooLarge, ErrRequestInvalid} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
