package models

import (
	"time"

	"github.com/google/uuid"
)

const (
	ConnectionActive    = "active"
	ConnectionSuspended = "suspended"
	ConnectionRevoked   = "revoked"

	StateConnectionSuspended = "connection_suspended"
	StateConnectionRevoked   = "connection_revoked"

	ReasonSuperseded       = "superseded"
	ReasonRerunUnsupported = "rerun_not_supported"
	ReasonNotLinked        = "repository_not_linked"
	ReasonPullNotRunnable  = "pull_request_not_open"
)

type GitHubApp struct {
	Configured bool
	AppID      int64
	Slug       string
	InstallURL string
	WebhookURL string
	CreatedAt  time.Time
}

type ManifestInput struct {
	Name         string
	Organization string
}

type GitHubManifest struct {
	PostURL   string
	Manifest  string
	ExpiresAt time.Time
}

type GitHubInstall struct {
	InstallURL string
	ExpiresAt  time.Time
}

type InstallResult struct {
	InstallationID int64
	Code           string
	State          string
}

type GitConnection struct {
	ID             uuid.UUID
	OrganizationID uuid.UUID
	Provider       string
	AccountLogin   string
	InstallationID int64
	State          string
	CreatedAt      time.Time
}

type ConnectedGitConnection struct {
	Connection GitConnection
	Created    bool
}

type ConnectionRepository struct {
	ExternalID    string
	FullName      string
	DefaultBranch string
	Private       bool
}

type ConnectionRepositories struct {
	Items     []ConnectionRepository
	Truncated bool
}
