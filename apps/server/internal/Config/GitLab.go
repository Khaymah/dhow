package config

import "time"

const (
	GitLabClientSecretLabel = "dhow/gitlab-oauth-secret/v1" //nolint:gosec // A key derivation label, not a credential. allow-secret
	GitLabAPITokenLabel     = "dhow/gitlab-api-token/v1"    //nolint:gosec // A key derivation label, not a credential. allow-secret
	GitLabFlowTTL           = 10 * time.Minute
	GitLabFlowsPerUser      = 20
	GitLabFlowWindow        = time.Hour
	GitLabCallbackPath      = "/connect/gitlab/callback"
	GitLabRequiredScope     = "api"
	GitLabTokenLifetime     = 365 * 24 * time.Hour
	GitLabTokenRenewBefore  = 30 * 24 * time.Hour
	GitLabTokenRenewBatch   = 50
	GitLabRenewLease        = 10 * time.Minute
	GitLabMaxResponseBytes  = 1 << 20
	GitLabMaxRetryAfter     = time.Hour
	GitLabEventUUIDMax      = 128
	GitLabDeployKeyTitle    = "Dhow deploy key (read only)"
	GitLabHookDescription   = "Dhow webhook"
	GitLabTokenName         = "dhow"
	GitLabDeveloperLevel    = 30
	GitLabMaintainerLevel   = 40
	GitLabPathMax           = 512
)
