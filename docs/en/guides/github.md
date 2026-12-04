[العربية](../../guides/github.md)

# Connect GitHub

Dhow talks to GitHub through one GitHub App that belongs to the server. Once it exists, each organization in Dhow links its GitHub account to an installation of that app, then links its projects to repositories of that account. You need no personal token, no deploy key and no webhook added by hand.

## Create the app

The server owner does this once, from "Server settings" then "Git providers". The required permission is `instance.settings.manage`.

```http
POST /api/v1/instance/git-providers/github/manifest
```

```json
{"Name": "dhow-acme", "Organization": ""}
```

Dhow answers with the post address `PostUrl` and a `Manifest`. The UI posts the manifest to GitHub, GitHub shows a confirmation page, then the browser returns to Dhow with a `code`. The UI then calls:

```http
POST /api/v1/instance/git-providers/github/manifest-callback
```

```json
{"Code": "<code-from-github>", "State": "<state-from-the-redirect>"}
```

- `Organization` is optional. Leave it empty to create the app on your personal account, or write a GitHub organization name to create it there.
- The manifest asks only for these permissions: `contents: read`, `metadata: read`, `pull_requests: read` and `checks: write`, plus the organization permission `members: read` to read the user's role when connecting. It asks for no `statuses` and no write access to code.
- The subscribed events are `push`, `pull_request` and `check_run`. GitHub always sends `installation`.
- Dhow exchanges the `code` for the private key, the webhook secret and the client secret, and stores them sealed with `Core/Keys`. None of them appears in a response, log or event. The response holds only `AppId`, `Slug` and `InstallUrl`.
- The `State` is single use, expires after 10 minutes, and is bound to the user who started the step.
- The server has one active app. A second attempt answers `409 GITHUB_APP_EXISTS`.

To remove the app: `POST /api/v1/instance/git-providers/github/remove`. Every connection built on it closes at once, and its projects stop receiving events and stop fetching.

## Connect an organization

An organization owner or admin does this (`git.connect`).

```http
POST /api/v1/organizations/{id}/git-connections/github/install
```

Dhow answers with `InstallUrl`, and the UI opens it on GitHub. After the user picks the account and the repositories, GitHub sends them back to Dhow, and the UI calls:

```http
POST /api/v1/organizations/{id}/git-connections/github/install-callback
```

```json
{"InstallationId": 123456, "Code": "<code-from-github>", "State": "<state-from-the-redirect>"}
```

Dhow does not trust the installation number that comes from the browser. It exchanges the `Code` for the user's token, checks that the installation is in that user's `GET /user/installations`, then that the user administers the owner of the installation. For a personal account, its id must equal the user id from `GET /user`. For an organization, `GET /user/memberships/orgs/{org}` must answer state `active` and role `admin`. After the check Dhow revokes the token at GitHub with `DELETE /applications/{client_id}/token` and discards it. Being a collaborator on a repository is not enough: only someone who administers the account or the organization is accepted. If you created the app before `members: read` was added, add it in the app settings on GitHub and accept it in the organization.

| Case | Answer |
|---|---|
| A new installation that belongs to the user | `201` with the connection |
| The installation is already bound to this organization | `200`, no change |
| The installation does not belong to the user, or the user does not administer it | `403 GITHUB_INSTALLATION_NOT_YOURS` |
| The installation is bound to another organization in Dhow | `409 GITHUB_INSTALLATION_TAKEN` |
| `State` expired, used, or from another user | `400 GITHUB_SETUP_INVALID` |
| The server has no app | `409 GITHUB_APP_NOT_CONFIGURED` |

To read the connections: `GET /api/v1/organizations/{id}/git-connections`. To close one: `POST .../git-connections/{connectionId}/revoke`. Repositories linked through it stop and are not deleted, and their state is `connection_revoked`.

## Link a repository

List the repositories of a connection, then link a project to one of them:

```http
GET /api/v1/organizations/{id}/git-connections/{connectionId}/repositories
```

```http
PUT /api/v1/organizations/{id}/projects/{projectId}/repository
```

```json
{"ConnectionId": "<connection-id>", "ExternalId": "<repository-id>", "DefaultBranch": "main"}
```

- `CloneUrl` is not needed with GitHub, and Dhow takes the address from GitHub itself.
- The list shows the first 500 repositories, and `Truncated` says the installation has more. When linking, Dhow searches all repositories up to 10000.
- The repository must be in the installation's repository list, and a public repository outside it is refused. Anyone with `project.manage` sees every repository of the installation and can link any of them, so install the app on GitHub only on the repositories Dhow should see.
- A project has one repository. If it is already linked to another repository, Dhow answers `409 REPOSITORY_ALREADY_LINKED`, and repeating the same request answers `200` with no change. The same repository can be linked to more than one project in the organization.
- Dhow reads the pipeline definition from GitHub through the API at the requested sha, with no clone.
- Dhow relies on the repository id, not its name. For each read of the definition, a branch or a pull request, and each check result, it asks for a token limited to that one repository, then reads the current name from GitHub. So a repository removed from the installation or renamed is never read or written by its old name, even if it became public.
- No checkout token is stored. Dhow mints a fresh token when each run starts, limited to one repository with `contents: read` only, hands it to the runner through secrets, and it expires within an hour.

## Events and check results

Dhow receives GitHub events on `POST /webhooks/github`. It verifies the signature on the raw body before reading anything, and answers as follows:

| Case | Answer |
|---|---|
| A valid signature and a new event | `202` |
| The same delivery id again | `200`, no effect |
| A wrong signature | `401 WEBHOOK_REJECTED` |
| GitHub is unavailable for verification | `503` with `Retry-After` |

- `push`: starts a run if the sha is really the branch head on GitHub. Otherwise the event is recorded as ignored with the reason `superseded`.
- `pull_request`: runs pull requests from the same repository. A pull request from a fork does not start a run without approval, and Dhow reads its origin from GitHub, not from the event. If you set `ForkPolicy` to `automatic`, a fork pull request gets a `contents: read` token for the private base repository during the checkout step. Keep manual approval for private repositories.
- `installation`: Dhow decides the state by asking GitHub, so replaying an old event has no effect.
- `check_run` with `rerequested`: recorded as ignored with the reason `rerun_not_supported`.

Dhow writes the result of each run to GitHub as a check run named `Dhow` with a short summary. It writes no logs and uses no `statuses`.

## Troubleshooting

| Code | Meaning | Fix |
|---|---|---|
| `GITHUB_APP_NOT_CONFIGURED` | The server has no GitHub App | The server owner creates it from "Server settings" |
| `GITHUB_APP_EXISTS` | An active app exists | Remove it first if you want to replace it |
| `GITHUB_SETUP_INVALID` | `State` or `Code` is not valid | Start again within 10 minutes, as the same user |
| `GITHUB_INSTALLATION_NOT_YOURS` | The installation is not among the user's installations, or the user does not administer its owner | Sign in to GitHub as the owner of the account, or an admin of the organization, that installed the app |
| `GITHUB_INSTALLATION_TAKEN` | The installation is bound to another organization | Close the connection in the other organization, or install the app on another account |
| `GITHUB_REQUEST_FAILED` | GitHub refused the request or did not answer | Check GitHub status and retry, and check that the app is not suspended |
| `GITHUB_MEMBERS_PERMISSION_MISSING` | The App cannot read organization members, so Dhow cannot confirm you administer the installation | In the App settings on GitHub grant the organization permission "Members: read", accept the new permission request on the installation, then connect again |
| `GITHUB_REPOSITORIES_TOO_MANY` | The installation has more than 10000 repositories and the wanted one is not in the first 10000 | Install the App only on the repositories you need |
| `GIT_CONNECTION_UNAVAILABLE` | The connection is suspended or closed | Re-enable the installation on GitHub, or connect the organization again |

When a rate limit is hit, Dhow postpones the request by the `Retry-After` from GitHub and does not retry before it.
