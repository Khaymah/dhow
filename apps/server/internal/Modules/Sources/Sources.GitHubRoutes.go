package sources

import (
	"net/http"

	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
)

const (
	instanceGitHubPath = "/instance/git-providers/github"
	connectionsPath    = "/organizations/{id}/git-connections"
)

func githubPolicies() []policy.Rule {
	return []policy.Rule{
		policy.Instance(http.MethodGet, instanceGitHubPath, policy.InstanceSettingsManage),
		policy.Instance(http.MethodPost, instanceGitHubPath+"/manifest", policy.InstanceSettingsManage),
		policy.Instance(http.MethodPost, instanceGitHubPath+"/manifest-callback", policy.InstanceSettingsManage),
		policy.Instance(http.MethodPost, instanceGitHubPath+"/remove", policy.InstanceSettingsManage),
		policy.Organization(http.MethodGet, connectionsPath, policy.ProjectRead, "id"),
		policy.Organization(http.MethodPost, connectionsPath+"/github/install", policy.GitConnect, "id"),
		policy.Organization(http.MethodPost, connectionsPath+"/github/install-callback", policy.GitConnect, "id"),
		policy.Organization(http.MethodPost, connectionsPath+"/{connectionId}/revoke", policy.GitConnect, "id"),
		policy.Organization(http.MethodGet, connectionsPath+"/{connectionId}/repositories", policy.ProjectManage, "id"),
	}
}
