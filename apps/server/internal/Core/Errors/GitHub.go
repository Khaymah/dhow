package apperrors

import "net/http"

const (
	CodeGitHubAppNotConfigured     = "GITHUB_APP_NOT_CONFIGURED"
	CodeGitHubAppExists            = "GITHUB_APP_EXISTS"
	CodeGitHubSetupInvalid         = "GITHUB_SETUP_INVALID"
	CodeGitHubInstallationNotYours = "GITHUB_INSTALLATION_NOT_YOURS"
	CodeGitHubInstallationTaken    = "GITHUB_INSTALLATION_TAKEN"
	CodeGitHubRequestFailed        = "GITHUB_REQUEST_FAILED"
	CodeGitConnectionUnavailable   = "GIT_CONNECTION_UNAVAILABLE"
	CodeRepositoryAlreadyLinked    = "REPOSITORY_ALREADY_LINKED"
	CodeGitHubMembersPermission    = "GITHUB_MEMBERS_PERMISSION_MISSING"
	CodeGitHubRepositoriesTooMany  = "GITHUB_REPOSITORIES_TOO_MANY"

	KeyGitHubAppNotConfigured     = "errors.githubAppNotConfigured"
	KeyGitHubAppExists            = "errors.githubAppExists"
	KeyGitHubSetupInvalid         = "errors.githubSetupInvalid"
	KeyGitHubInstallationNotYours = "errors.githubInstallationNotYours"
	KeyGitHubInstallationTaken    = "errors.githubInstallationTaken"
	KeyGitHubRequestFailed        = "errors.githubRequestFailed"
	KeyGitConnectionUnavailable   = "errors.gitConnectionUnavailable"
	KeyRepositoryAlreadyLinked    = "errors.repositoryAlreadyLinked"
	KeyGitHubMembersPermission    = "errors.githubMembersPermission"
	KeyGitHubRepositoriesTooMany  = "errors.githubRepositoriesTooMany"
)

func GitHubAppNotConfigured() *AppError {
	return New(http.StatusConflict, CodeGitHubAppNotConfigured, KeyGitHubAppNotConfigured)
}

func GitHubAppExists() *AppError {
	return New(http.StatusConflict, CodeGitHubAppExists, KeyGitHubAppExists)
}

func GitHubSetupInvalid() *AppError {
	return New(http.StatusBadRequest, CodeGitHubSetupInvalid, KeyGitHubSetupInvalid)
}

func GitHubInstallationNotYours() *AppError {
	return New(http.StatusForbidden, CodeGitHubInstallationNotYours, KeyGitHubInstallationNotYours)
}

func GitHubInstallationTaken() *AppError {
	return New(http.StatusConflict, CodeGitHubInstallationTaken, KeyGitHubInstallationTaken)
}

func GitHubRequestFailed(err error) *AppError {
	e := New(http.StatusBadGateway, CodeGitHubRequestFailed, KeyGitHubRequestFailed)
	e.Err = err
	return e
}

func GitConnectionUnavailable() *AppError {
	return New(http.StatusConflict, CodeGitConnectionUnavailable, KeyGitConnectionUnavailable)
}

func RepositoryAlreadyLinked() *AppError {
	return New(http.StatusConflict, CodeRepositoryAlreadyLinked, KeyRepositoryAlreadyLinked)
}

func GitHubMembersPermission() *AppError {
	return New(http.StatusConflict, CodeGitHubMembersPermission, KeyGitHubMembersPermission)
}

func GitHubRepositoriesTooMany() *AppError {
	return New(http.StatusConflict, CodeGitHubRepositoriesTooMany, KeyGitHubRepositoriesTooMany)
}
