package config

import "time"

const (
	GitHubAPIURL              = "https://api.github.com"
	GitHubWebURL              = "https://github.com"
	GitHubAPIVersion          = "2022-11-28"
	GitHubUserAgent           = "dhow"
	GitHubAppKeySealLabel     = "dhow/github-app-key/v1"
	GitHubAppWebhookSealLabel = "dhow/github-app-webhook/v1" //nolint:gosec // A key derivation label, not a credential.
	GitHubAppClientSealLabel  = "dhow/github-app-client/v1"
	GitHubWebhookPath         = "/github"
	GitHubCallbackPath        = "/git/github/installed"
	GitHubManifestBackPath    = "/settings/git-providers/github/created"
	GitHubFlowTTL             = 10 * time.Minute
	GitHubStateBytes          = 32
	GitHubJWTLifetime         = 9 * time.Minute
	GitHubJWTBackdate         = 60 * time.Second
	GitHubTokenCacheFor       = 50 * time.Minute
	GitHubTokenSafety         = time.Minute
	GitHubRepositoriesMax     = 500
	GitHubPageSize            = 100
	GitHubPagesMax            = 10
	GitHubSearchPagesMax      = 100
	GitHubDefinitionMax       = 256 << 10
	GitHubCheckName           = "Dhow"
	GitHubCheckTitle          = "Dhow"
	GitHubRateLimitFallback   = time.Minute
	GitHubRetryAfterMax       = time.Hour
	GitHubFailureRetry        = 30 * time.Second
	GitHubStartPerUser        = 20
	GitHubStartWindow         = time.Hour
)
