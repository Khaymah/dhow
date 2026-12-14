[العربية](../../guides/about-and-doctor.md)

# About Dhow and the server checks

The **About Dhow** page (`/about`, under **Monitoring** in the side menu) shows the version that runs now, the links to the docs, and the license. The instance owner also sees the server checks that `dhow-server doctor` prints, with the same fix sentences. The decision is [ADR-0112](../../../Plan/ADR/0112-about-page-and-server-doctor.md).

## Who sees what

Every signed-in user sees **Version and build**: the version number, the commit, the build date, and whether the server is ready. The **Server checks** card is for the instance owner only, the account created in the first setup. The server sends no check to an ordinary member, neither in the page nor in the API. The readiness a member sees is the same as the public `/api/v1/health/ready` probe returns. The server keeps the result of the checks for two seconds, so opening the page again and again does not multiply the requests to the database. An API key cannot read this page with the instance owner's rights.

## Server checks

Each check has a state shown with a word and an icon, not with color alone: **Healthy**, **Note**, **Warning**, or **Failed**. When the state is not healthy, a **Fix:** line appears under the check. It is the same sentence `dhow-server doctor` prints, in the language of the page.

| Check | What it checks |
|---|---|
| Database | That the server reaches PostgreSQL |
| Database migrations | That the shape of the database fits this version |
| Server settings reload | That the last reload of the settings worked |
| Keyring | That the key file holds every key version the database needs |
| Today's log storage | That today's log table exists |
| Free disk space for the server data | Warning under 5 GiB and failure under 1 GiB |
| Server clock against the database clock | Warning at a 5 second difference and failure at 30 seconds |
| Kernel MPTCP | Warning while MPTCP is on (CVE-2026-98432) |
| Live stream reaches the browser on time | Appears only after a browser has reported. Warning, never failure, when a browser in the last 24 hours did not get the first live event in time, which means the reverse proxy holds the stream in a buffer. The fix line names the proxy setting, and the page links to [Turn off buffering for live streams](../install/reverse-proxy.md#turn-off-buffering-for-live-streams) |

The server also shows where each setting (`DHOW_*`) comes from: the environment, the database, or the default. These are note rows with no fix, with the same sentence `dhow-server doctor` prints. A setting that comes from the environment is locked in the dashboard.

The live stream check has no sentence in `dhow-server doctor`, because only a browser can measure it. Each page load of a signed-in user sends one small report with one word: the first live event came in time, or it did not. The server keeps only the last word and its time, in memory, and forgets it when it restarts. An instance nobody opened yet shows no row, so a quiet instance never gets a false warning.

Checks that need root on the host do not run inside the server, because the server does not run as root. The update helper writes them, as the next section explains.

## Host checks the update helper writes

On an installer (systemd) install, the update helper runs as root about every 10 minutes through `dhow-update.timer`. Each time it checks the host and writes the result to `/var/lib/dhow/update/host.json`, and the server reads that file read-only. The server accepts the file only if root owns it and it has the strict schema, and it shows no numbers and no paths, only the sentence of the check and the sentence of the fix. `dhow-server doctor` runs the same checks directly and prints the same sentences.

| Check | When it warns |
|---|---|
| Age of the last backup | Warning when the last backup is 48 hours old or more. That means the daily backup timer missed at least one whole run. If no backup was taken yet it is a note only, because the daily backup is optional in the installer. The age comes from the backup file name, and counts both the backup folder and the folder of the backups taken before an update |
| Update and backup timers | Warning if `dhow-update.path`, `dhow-update.timer`, `dhow-update-recover.service` or `dhow-backup.timer` is not enabled. `dhow-backup.timer` is checked only if its file exists |
| Update helper | Warning if the helper has not written its report for more than 3 hours, or never. The other host checks are then hidden because they are old |
| Update stopped | Failure if the state of the last update is `NEEDS_ATTENTION` |
| systemd unit | Warning if `dhow.service` differs from the unit shipped with this release |
| File permissions | Failure if the owner or the mode of a file in `/etc/dhow`, or of the binary, changed |

Each check that is not healthy shows why it failed and one fix step, with the same sentence in the server and in the command, and a link to a page that explains it. On a Compose install, or a manual install without the helper, these checks do not appear in the web app, and `dhow-server doctor` stays available on the host.

## What never appears

The server never returns a secret value, a setting value, a file path, or a database error text. It returns the name of the check, its state, and the fix sentence only. A test in the code plants secret values and paths and checks that none of them is in the response.

## The reload bar

If the server was updated after you opened the page, a bar appears at the top: **A newer version of Dhow is running** with a **Reload the page** button. The web app compares the version, the commit and the build date it got when it opened with what `GET /api/v1/system/doctor` returns now, which needs a signed-in user. It asks once every five minutes only, and stops while the tab is hidden. If the server is down during the update, it retries every ten seconds until the server is back.

## License

Dhow is free software under AGPL-3.0. The commercial features under the `ee/` folder have a separate license, the Dhow Enterprise License. The details are in [Editions and licensing](../editions-and-licensing.md).

## The API

`GET /api/v1/system/doctor` answers with `ServerBuild` (`Version`, `Commit` and `BuiltAt`) and `Health`, and with a `Checks` field for the instance owner only. Each check has `Code`, `Status` and `Title`, and `Fix` and `DocsPath` for a warning or a failure. The language comes from the `Accept-Language` header. The public `GET /api/v1/meta` answers with neither the version, the commit nor `ServerBuild`, so someone who is not signed in cannot tell which release runs. The build date is the time of the commit the binary was built from, so the build stays reproducible with the same output.
