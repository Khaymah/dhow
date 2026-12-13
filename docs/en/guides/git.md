[العربية](../../guides/git.md)

# Link a Git repository

Dhow links each project to one Git repository. This page covers generic Git: Gitea, Forgejo and any Git server that speaks SSH or https. GitHub has its own page: [Connect GitHub](github.md). Linking GitLab is in the section [Connect GitLab](#connect-gitlab) below. The dashboard steps are in [Projects and runs](projects.md#link-a-repository); this page shows them with the API.

## The address

```http
PUT /api/v1/organizations/{id}/projects/{projectId}/repository
```

```json
{"CloneUrl": "ssh://git@git.example.com:2222/team/app.git", "DefaultBranch": "main"}
```

- Dhow accepts `ssh://user@host[:port]/path`, `user@host:path` (turned into `ssh://`), and `https://host[:port]/path` for a public repository without a password.
- Dhow refuses an IP address, a password in the address, `..`, a path or name that starts with `-`, and any other address such as `file://` and `ext::`.
- Linking needs `project.manage` on the project. With SSH, Dhow connects to the server on every `PUT`, so it accepts 30 such requests an hour per user and 120 per organization, then answers `429`.
- The first link answers `201` with the webhook secret (`WebhookSecret`). **Copy it now: it is never shown again.** Any later `PUT` answers `200` without a secret, and keeps the deploy key and the webhook address.

## The deploy key

For SSH, Dhow makes an Ed25519 key for the repository. Its public half is in `DeployKeyPublic`: add it to the Git server as a read-only deploy key. The private half stays encrypted on the server, and never appears in an answer or a log.

To rotate it, use `POST .../repository/rotate-deploy-key`. The previous key keeps working for 24 hours, or until you call `POST .../repository/confirm-deploy-key` after adding the new one.

## The host key

For SSH, Dhow connects to the server, fetches its host key and shows its fingerprint in `PendingHostKeyFingerprint`, such as `SHA256:...`. Compare it with the fingerprint the server itself shows, then pin it:

```http
POST /api/v1/organizations/{id}/projects/{projectId}/repository/confirm-host-key
```

```json
{"Fingerprint": "SHA256:..."}
```

Dhow never pins a key by itself. If the server's key changes, the new one waits until you confirm it, and the old one stays in use. Until the first confirmation, Dhow records webhooks and ignores them.

Dhow does not connect to an internal or reserved address (loopback, private networks, link-local, CGNAT and cloud metadata addresses), also when DNS answers with one. If your Git server is on your internal network, add its range to `DHOW_GIT_ALLOW_PRIVATE_CIDRS`. See [Configuration](../install/configuration.md#server-variables).

## Webhooks

The answer has `WebhookUrl`, such as `https://dhow.example.com/webhooks/git/<HookId>`. Its last part is random, not the repository id.

- **Gitea and Forgejo:** add a Gitea or Forgejo webhook with the address and the secret, content type `application/json`, and push events only. Dhow accepts `X-Forgejo-Signature`, `X-Gitea-Signature` and `X-Hub-Signature-256`.
- **Any other server:** send a `POST` from a script (such as `post-receive`) with this body:

```json
{"Ref": "refs/heads/main", "Sha": "<commit-sha>"}
```

and two headers: `X-Dhow-Delivery` with a unique id for the request, and `X-Dhow-Signature` with the time in unix seconds and a hex HMAC-SHA256 with the secret over the time, a dot and the body:

```text
X-Dhow-Delivery: <delivery-id>
X-Dhow-Signature: t=<unix-seconds>,v1=<hex(HMAC-SHA256(secret, t + "." + body))>
```

An example with `openssl`:

```sh
t=$(date +%s)
sig=$(printf '%s.%s' "$t" "$body" | openssl dgst -sha256 -hmac "$secret" -hex | sed 's/^.* //')
curl -sS -X POST "$url" -H "X-Dhow-Delivery: $(uuidgen)" -H "X-Dhow-Signature: t=$t,v1=$sig" --data "$body"
```

What Dhow does with each request:

| Case | Answer |
|---|---|
| A good signature and a new request | `202`, also when it is ignored (an event other than push, a deleted branch, an archived project, or a host key nobody confirmed) |
| The same request again within 3 days, with the same id or the same body | `200` without any effect |
| A wrong signature, the secret of another repository, a changed body, a `t` older than 5 minutes, or an unknown address | `401 WEBHOOK_REJECTED`, always the same answer |
| A good signature without a request id, or with an invalid branch or sha | `422 VALIDATION_FAILED` |
| A body larger than `DHOW_WEBHOOK_MAX_BYTES` | `413` |
| More than 300 requests a minute to one address, or 1200 from one client | `429` with `Retry-After` |

Dhow does not keep the request body, because it can hold names and email addresses. It keeps the id, a digest of the body, the branch, the sha and the outcome only, and deletes them after 30 days.

To rotate the secret, use `POST .../repository/rotate-webhook-secret`. The new secret is shown once, and the old one stops working at once.

## Connect GitLab

Dhow links a GitLab project in two ways: sign in with OAuth2 and Dhow prepares everything itself, or link by hand. In both ways Dhow reaches the repository with a read-only deploy key made for this repository, and it receives webhooks on an address and with a secret made for it.

**Dhow never keeps the user's token.** It uses the token for this one linking request, then revokes it in GitLab before it answers. It is not stored in the database, a log, an event or a run secret. No response shows a token, a private key or a secret.

### Register a GitLab application

The instance owner registers an OAuth application once for each GitLab server (GitLab.com or your own server). This needs `DHOW_PUBLIC_URL`, because the return address is built from it.

1. In GitLab open Preferences, then Applications, and create a new application.
2. Set the Redirect URI to `<DHOW_PUBLIC_URL>/connect/gitlab/callback`, turn on Confidential, and choose the `api` scope only.
3. Save the application in Dhow with `instance.settings.manage`:

```http
PUT /api/v1/instance/settings/gitlab-applications
```

```json
{"BaseUrl": "https://gitlab.example.com", "ClientId": "<application-id>", "ClientSecret": "<secret>"}
```

- The address is `https://` with a DNS name, no password and no query. The secret is write-only and never comes back in a response.
- `GET` lists the applications without their secrets, and `DELETE .../{applicationId}` removes an application. Repositories that are already linked keep working after the removal.

### Link by signing in to GitLab

The user needs `project.manage` on the project, and needs to be Maintainer or Owner on the GitLab project. The project must have no repository.

In the web app: open the project repository, choose "GitLab", type the server address and the project path, then press "Sign in to GitLab". After you agree, GitLab sends you back to the project page. The "Link by hand" button on the same page opens [Link by hand](#link-by-hand). Registering the application is done with the request below only.

```http
POST /api/v1/organizations/{id}/projects/{projectId}/repository/gitlab/start
```

```json
{"BaseUrl": "https://gitlab.example.com", "Project": "group/subgroup/name"}
```

Dhow answers with the sign-in address (`AuthorizeUrl`) to open in the browser. The step is valid for 10 minutes and one use, and a `state` value and PKCE protect it. After the user agrees, GitLab sends the browser back to `/connect/gitlab/callback` with `code` and `state`, and the web app sends them to:

```http
POST /api/v1/organizations/{id}/projects/{projectId}/repository/gitlab/callback
```

```json
{"State": "<state>", "Code": "<code>"}
```

Then Dhow does this, in order:

1. It checks the `state`, and that the user and the project are the ones that started the step.
2. It refuses a token that does not belong to the Dhow application with `GITLAB_FLOW_INVALID`, a token without the `api` scope with `GITLAB_SCOPE_MISSING`, and a user whose role is lower than Maintainer with `GITLAB_PROJECT_ACCESS`. It refuses the link if the SSH host in the repository address is not the GitLab host you typed. In that case use [Link by hand](#link-by-hand).
3. It creates in GitLab a read-only key (deploy key), and a push and tag push webhook with a secret made for this repository.
4. It creates a project access token with the Developer role and the `api` scope for about a year. Dhow uses it to send commit statuses and to check that the commit is the head of the branch. Dhow renews it 30 days before it expires. If GitLab does not allow the token, the link finishes without commit statuses and without this check.
5. It revokes the user's token, then answers `201`.

As with a generic Git repository, the host key waits until [you confirm its fingerprint](#the-host-key). If the link fails after the key, the webhook and the token were created in GitLab, Dhow tries to delete them, and if that fails you delete them in GitLab yourself.

If GitLab refuses the project token when Dhow renews it or uses it, Dhow shows the repository state "The GitLab token does not work", records it in the audit log, and stops using the token. Webhooks are still accepted without the head check, and commit statuses stop. Unlink the repository and link it again to fix it. Dhow counts a `401` answer as a refused token. For a `403` answer, Dhow asks GitLab about the token itself, and counts the token as refused only if GitLab says it is revoked or expired. Otherwise Dhow treats the `403` as a temporary failure and tries again later. If your GitLab version cannot renew the project token, the repository state shows "This GitLab cannot renew the token" and the audit log records it once. The token keeps working until it expires. Unlink the repository and link it again before then.

The project token has the Developer role, and GitLab does not let this role send a commit status on a protected branch unless it is allowed to merge into it. The default branch of every new project is protected, and only Maintainers can merge into it. So when GitLab answers 403 to a commit status and the token still works, Dhow does not try again, shows the repository state "GitLab refused the commit status", and records it in the audit log once. Webhooks and the head check still work, and statuses on branches that are not protected are still sent. To fix it, open in GitLab: Settings, then Repository, then Protected branches, and set "Allowed to merge" to Developers and Maintainers for this branch. Or leave statuses off for it. The repository state goes back to "Ready" on the first status GitLab accepts ([ADR-0146](../../../Plan/ADR/0146-gitlab-status-refused-on-protected-branches.md)).

### Link by hand

For a GitLab server that the instance owner has no application for:

```http
POST /api/v1/organizations/{id}/projects/{projectId}/repository/gitlab/manual
```

```json
{"BaseUrl": "https://gitlab.example.com", "Project": "group/subgroup/name"}
```

It answers `201` with the public key `DeployKeyPublic`, the webhook address `WebhookUrl` and its secret `WebhookSecret`, and the secret is shown once. Add the key in GitLab as a read-only key, add the webhook for push and tag push events, and put the secret in the Secret token field. If the SSH port is not 22, add `CloneUrl` in the form `ssh://git@host:port/group/name.git`.

### The difference between the two ways

| | Sign in with OAuth2 | By hand |
|---|---|---|
| The key and the webhook | Dhow creates them in GitLab | You add them |
| Commit statuses | Sent to GitLab under the name `dhow` | Not sent |
| Checking that the commit is the head of the branch | Dhow checks GitLab before the run | No check, and the checkout decides later |
| Renewing the key and the secret | Unlink the repository and link it again | `rotate-deploy-key` and `rotate-webhook-secret` |

### Webhooks from GitLab

The webhook address is `/webhooks/gitlab/<HookId>`, and GitLab sends the secret in the `X-Gitlab-Token` header. Dhow compares it in constant time, and a wrong secret always answers `401 WEBHOOK_REJECTED` with no effect. Dhow accepts push and tag push events only, and ignores the rest. If the commit in the webhook is not the head of the branch or the tag at GitLab (or the branch was deleted), Dhow records the result `superseded` and starts no run. If Dhow cannot ask GitLab (a server error, the rate limit or a timeout), it answers `503` with `Retry-After` and records nothing, so you send it again later. If GitLab refuses the token (`401` or `403`), Dhow accepts the webhook without this check and records the reason on the delivery. A duplicate webhook is recognised before any question to GitLab.

Dhow does not need to read the pipeline file through the GitLab API: a discovery job reads it with the deploy key, like generic Git.

## Unlink the repository

```http
DELETE /api/v1/organizations/{id}/projects/{projectId}/repository
```

It needs `project.manage`. The deploy key and the webhook stop at once, Dhow erases the stored key and secret, cancels the open runs with `REPOSITORY_UNLINKED` and abandons the commit statuses it has not sent: a webhook to the old URL answers `401`, and no new run starts until you link a repository again. Linking again makes a new key, a new URL and a new secret. Remove the key and the webhook from the Git server too.

When you linked by signing in to GitLab, Dhow tries to revoke the project token at GitLab on unlink, and writes to the log if that fails. The key and the webhook that Dhow created stay in GitLab, so delete them in the GitLab project settings yourself.
