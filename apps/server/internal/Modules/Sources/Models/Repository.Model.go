package models

import (
	"time"

	"github.com/google/uuid"
)

const (
	ProviderGitHub  = "github"
	ProviderGitLab  = "gitlab"
	ProviderGeneric = "generic"

	TransportHTTPS = "https"
	TransportSSH   = "ssh"

	StateReady                    = "ready"
	StateHostKeyUnconfirmed       = "host_key_unconfirmed"
	StateGitLabAccessLost         = "gitlab_token_lost"
	StateGitLabRenewalUnsupported = "gitlab_token_renewal_unsupported"
	StateGitLabStatusRefused      = "gitlab_status_refused"

	DefaultBranch = "main"
)

type Repository struct {
	ID                         uuid.UUID
	OrganizationID             uuid.UUID
	ProjectID                  uuid.UUID
	Provider                   string
	CloneURL                   string
	Transport                  string
	FullName                   string
	DefaultBranch              string
	HookID                     string
	DeployKeyPublic            string
	PreviousDeployKeyPublic    string
	PreviousDeployKeyExpiresAt *time.Time
	HostKey                    string
	HostKeyFingerprint         string
	PendingHostKeyFingerprint  string
	State                      string
	SetupMode                  string
	CommitStatuses             bool
	LastDeliveryAt             *time.Time
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
}

type LinkInput struct {
	CloneURL      string
	DefaultBranch *string
	ConnectionID  *uuid.UUID
	ExternalID    string
}

type Linked struct {
	Repository    Repository
	WebhookSecret string
	Created       bool
}
