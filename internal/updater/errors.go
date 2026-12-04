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
	CodePaced              = "UPDATE_PACED"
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
	CodeUnsafeDirectory    = "UPDATE_UNSAFE_DIRECTORY"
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

var messages = map[string]string{
	CodeRequestInvalid:     "the update request was refused because it does not match the rules for a request",
	CodeNotNewer:           "the requested version is not newer than the installed one",
	CodeNotInFeed:          "the requested version is not in the signed update feed",
	CodeWindowClosed:       "the update window of the request has passed",
	CodeFailedBefore:       "this version failed on this machine before, so it is not tried again by policy",
	CodeNoArtifact:         "the release has no archive for this machine",
	CodeArtifactBad:        "the archive of the release is not valid",
	CodePreflightSpace:     "there is not enough free disk space for the update",
	CodePreflightPostgres:  "the PostgreSQL version or the pg_dump version does not match what the update needs",
	CodePreflightFloor:     "the installed version is too old for a direct update, or the release schema floor is not valid",
	CodePreflightMigrate:   "a migration of the new version failed on a restored copy of the backup",
	CodeBackupFailed:       "the backup before the update failed",
	CodeSwapFailed:         "the new binary could not be installed or started",
	CodeHealthFailed:       "the new version did not become healthy, so the previous version was restored",
	CodeInterrupted:        "the update was cut short and the previous version was restored",
	CodeRollbackNotAllowed: "the rollback is not allowed now",
	CodeConfirmRequired:    "the rollback needs the version typed as a confirmation",
	CodeNeedsAttention:     "the update failed and the rollback failed too, so dhow is stopped and needs repair by hand",
	CodeUnsafeDirectory:    "an update directory is not owned and protected as the updater requires, so nothing was done",
	CodeManualRollback:     "the previous version was restored by the owner",
	CodeInternal:           "the update stopped because of an internal error",
}

func messageFor(code string) string {
	if text, ok := messages[code]; ok {
		return text
	}
	if len(code) > 5 && code[:5] == "FEED_" {
		return "the update feed could not be used"
	}
	return messages[CodeInternal]
}
