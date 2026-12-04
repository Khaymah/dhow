[العربية](../../install/updates.md)

# The update check

This page is for whoever runs a Dhow server. It explains how the server learns that a new version exists, exactly what reaches the update feed, and how to turn the check off. The decision and its details are in [ADR-0142](../../../Plan/ADR/0142-update-check-policy-and-proxy.md).

## What Dhow does

The server checks the official update feed about every 6 hours, plus a random delay of up to 30 minutes so that servers do not all check at the same moment. It reads signed files, verifies their signatures, and stores the latest announced version. The server downloads no binary and installs nothing by itself. It shows the instance owner the new version on the **Updates** page, and sends an email when a security update is released. Installation starts only when the owner presses **Update now**, and a separate service runs it, as in [Upgrading with the update button](upgrades.md#upgrading-with-the-update-button).

When a check fails the server waits one hour, then doubles the wait up to 12 hours. The instance owner can press **Check now**, limited to one check per minute. If you ask before a minute has passed since the last check, or while another server instance is checking, the server answers `429 RATE_LIMITED` with a `Retry-After` header, makes no connection, and writes no check request to the audit log.

The server needs a direct connection to PostgreSQL, because the check lock is tied to the session. Do not run it through PgBouncer in transaction mode, where the session changes between statements and the lock is lost.

## What reaches the update feed

Requests go to `khaymah.github.io` for the signed files and to `github.com` for the release description file. What each of them can see:

| Information | Does it arrive? |
|---|---|
| The IP address the server connects from | Yes, because any connection reveals it |
| The time and the number of checks | Yes, about every 6 hours |
| The `User-Agent` header | Yes, with the value `Dhow` only, no version number |
| The `Accept` header | Yes, with the value `application/json` |
| The `If-None-Match` header | Yes, holding an `ETag` value the feed itself sent earlier |
| The `Accept-Encoding` header | No, because we ask for no compression |
| The installed Dhow version | No |
| The domain name or public address of the server | No |
| Any identifier for the instance, organization or user | No |
| Cookies, credentials or any query in the address | No |
| The channel (`stable` or `rc`) | No, the feed publishes every channel and the server chooses locally |
| The policy and the update window | No |

The connection uses TLS, so the feed also sees the requested host name, and whoever watches the network sees that the server contacted these two hosts. Dhow sends no statistics and no error reports to anyone.

## How we know the files are genuine

The first `root.json` is built into the Dhow binary. Every downloaded file is checked before we trust it:

- The signature is valid and comes from a key inside the chain of trust.
- The file's version number is not older than the last one we accepted.
- The file has not expired.
- Its size is within the limit for its type.

If any check fails the server rejects the whole file, what is stored stays as it was, and the error code appears on the page. The stored state is sealed with the server's key, so nothing written to the database outside that seal is believed. If it cannot be opened, the server starts again from the built-in root and verifies again, writes the audit event `system.updates.state_reset`, and `dhow-server doctor` shows a warning until a check succeeds. The old state stays in the database until a check succeeds and replaces it.

## Policy

| Policy | What happens in this release |
|---|---|
| `notify` | Notification only, and it is the default |
| `security` | Stored, and the server installs nothing by itself, so it only notifies |
| `all` | Stored, and the server installs nothing by itself, so it only notifies |

The page shows the stored policy and the effective policy together. The effective one is always `notify` in this release, so nothing installs automatically. We store the other values so the owner's choices are not lost when automatic installation becomes available in a later release. The **Update now** button works whatever the policy is.

## Settings

The instance owner changes them from **Server settings**, then **Updates**, and the step needs the account's second factor. Each setting has an environment variable, and when the variable is set it wins. The details are in [Configuration](configuration.md#dashboard-settings).

| Variable | Values | Default |
|---|---|---|
| `DHOW_UPDATE_CHECK` | `on` or `off` | `on` |
| `DHOW_UPDATE_POLICY` | `notify`, `security` or `all` | `notify` |
| `DHOW_UPDATE_WINDOW` | `HH:MM-HH:MM` in UTC, or empty | empty |
| `DHOW_UPDATE_CHANNEL` | `stable` or `rc` | `stable` |

## An alternate source and a proxy

On closed networks the check can go through an HTTP proxy, or read from an internal mirror of the feed.

```bash
HTTPS_PROXY=http://proxy.internal:3128
DHOW_UPDATE_URL=https://updates.internal.example.com/dhow/
```

- **The proxy.** Dhow reads `HTTPS_PROXY` (or `https_proxy`) and uses it for the update check. The server's connection to sign-in providers (OIDC) also goes through it, and that connection reads `HTTP_PROXY` and `NO_PROXY` too, by the Go rules. No other program the server starts inherits the proxy: the backup tools (`pg_dump` and `pg_restore`) start with a limited environment: `PATH`, `HOME`, `TMPDIR`, the time zone, the language, and the `PG` variables Dhow sets itself, When the tool is `docker` or `podman`, such as a Compose command, it inherits the environment of the command because Compose needs its variables, except the `PG` variables, the proxy variables and every variable whose name marks a secret, such as `DHOW_SECRET_KEY`, `DHOW_DATABASE_URL` and every name with `SECRET`, `PASSWORD` or `TOKEN`. So neither the server secret nor a proxy variable reaches them. The runner and the `dhow` command each use the environment of their own process. The address must be `http://` or `https://` with no path, and credentials are not accepted with `http://` because they would be sent in clear text, so the server refuses to start. We validate the proxy address before connecting to it, and we never write its credentials in an error message.
- **The proxy limit.** With a proxy, the proxy resolves the final host name and follows redirects, so we do not check the final destination address ourselves. What protects the content is the signature and the hash, and redirects are limited to known hosts.
- **The mirror.** `DHOW_UPDATE_URL` is an `https://` address with no credentials and no query. Dhow reads both the signed files and the release description file from it. The signature is checked as usual, so a mirror cannot change anything.
- **Private networks.** Dhow connects to a private address only when the proxy or the mirror is on it. Link-local addresses and cloud metadata addresses are always refused, even when a host name points to one.

## Turning the check off

Set `DHOW_UPDATE_CHECK=off` in the environment file, or change it in the dashboard. The server then opens no connection for this purpose, the **Check now** and **Update now** buttons do nothing, and the request is answered with the code `UPDATE_CHECK_OFF`. If there is no request, the update service ends at once without any connection. The interactive installer asks: can this server reach the internet? If you answer no, it writes this variable for you.

While it is off the last stored data stays, and the missing check is not counted as an error by `dhow-server doctor`. Look for new versions yourself on the [releases page](https://github.com/Khaymah/dhow/releases).

## Check errors

| Code | Meaning | What to do |
|---|---|---|
| `FEED_UNREACHABLE` | We could not reach the feed | Check the network, the proxy and the firewall |
| `FEED_SIGNATURE_INVALID` | A wrong signature, or a root outside the chain | Do not ignore it. It may mean interception on the way or a fake feed |
| `FEED_EXPIRED` | The files have expired | Correct the server clock, then check again |
| `FEED_ROLLBACK` | The feed went back to a lower number than accepted | Do not ignore it. What is stored stays as it is |
| `FEED_TOO_LARGE` | A file is larger than the limit | The server rejects it whole |
| `FEED_MALFORMED` | The content is not valid | The server rejects it whole |

In every case the last verified data stays as it was, and appears on the page with the error code.

## The security mail

When a new version with a security fix appears (severity other than `none`), Dhow sends one email to each instance owner, up to 10 addresses, and never repeats it for the same version. This works only when email is configured in **Server settings**. The message states the version, the severity, the advisory number, the release notes and the link to the updates page.

## Checking with the doctor command

`dhow-server doctor` and the **Server status** page show two checks: the health of the update check (when it last succeeded, whether it expired, whether it failed), and the difference between the server clock and the clock the feed server reported (a value the feed server itself supplies, which we cannot verify). A large difference is a warning, because it makes files look expired or from the future.
