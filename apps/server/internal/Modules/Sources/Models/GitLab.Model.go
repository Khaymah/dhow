package models

import (
	"time"

	"github.com/google/uuid"
)

const (
	SetupOAuth  = "oauth"
	SetupManual = "manual"

	NoteHeadUnchecked = "head_check_skipped"
)

type GitLabApplication struct {
	ID          uuid.UUID
	BaseURL     string
	ClientID    string
	RedirectURI string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type GitLabApplicationInput struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
}

type GitLabChoice struct {
	BaseURL     string
	RedirectURI string
}

type GitLabFlowInput struct {
	BaseURL string
	Project string
}

type GitLabFlow struct {
	AuthorizeURL string
	ExpiresAt    time.Time
}

type GitLabCallback struct {
	State string
	Code  string
}

type GitLabManualInput struct {
	BaseURL       string
	Project       string
	CloneURL      string
	DefaultBranch *string
}
