package apperrors

import "net/http"

const (
	CodeGitLabAppNotRegistered = "GITLAB_APP_NOT_REGISTERED"
	CodeGitLabPublicURLMissing = "GITLAB_PUBLIC_URL_MISSING"
	CodeGitLabFlowInvalid      = "GITLAB_FLOW_INVALID"
	CodeGitLabScopeMissing     = "GITLAB_SCOPE_MISSING"
	CodeGitLabProjectAccess    = "GITLAB_PROJECT_ACCESS"
	CodeGitLabUnavailable      = "GITLAB_UNAVAILABLE"
	CodeRepositoryManaged      = "REPOSITORY_MANAGED_BY_PROVIDER"

	KeyGitLabAppNotRegistered = "errors.gitlabAppNotRegistered"
	KeyGitLabPublicURLMissing = "errors.gitlabPublicUrlMissing"
	KeyGitLabFlowInvalid      = "errors.gitlabFlowInvalid"
	KeyGitLabScopeMissing     = "errors.gitlabScopeMissing"
	KeyGitLabProjectAccess    = "errors.gitlabProjectAccess"
	KeyGitLabUnavailable      = "errors.gitlabUnavailable"
	KeyRepositoryManaged      = "errors.repositoryManagedByProvider"
)

func GitLabAppNotRegistered() *AppError {
	return New(http.StatusUnprocessableEntity, CodeGitLabAppNotRegistered, KeyGitLabAppNotRegistered)
}

func GitLabPublicURLMissing() *AppError {
	return New(http.StatusUnprocessableEntity, CodeGitLabPublicURLMissing, KeyGitLabPublicURLMissing)
}

func GitLabFlowInvalid() *AppError {
	return New(http.StatusBadRequest, CodeGitLabFlowInvalid, KeyGitLabFlowInvalid)
}

func GitLabScopeMissing() *AppError {
	return New(http.StatusUnprocessableEntity, CodeGitLabScopeMissing, KeyGitLabScopeMissing)
}

func GitLabProjectAccess() *AppError {
	return New(http.StatusUnprocessableEntity, CodeGitLabProjectAccess, KeyGitLabProjectAccess)
}

func GitLabUnavailable(err error) *AppError {
	e := New(http.StatusBadGateway, CodeGitLabUnavailable, KeyGitLabUnavailable)
	e.Err = err
	return e
}

func RepositoryManaged() *AppError {
	return New(http.StatusConflict, CodeRepositoryManaged, KeyRepositoryManaged)
}
