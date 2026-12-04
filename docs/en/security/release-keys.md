[العربية](../../security/release-keys.md)

# Release keys and the update feed

Dhow checks updates through a signed update feed that follows the TUF standard. This page explains who holds the signing keys, how they are created, what Dhow does when a check fails, and how you can verify a release yourself.

The goal is that whoever controls GitHub Pages, or your network, cannot push Dhow into downloading a file the maintainer did not sign.

Note: signing, publishing and verification are ready in the repository. The update check in the web app arrives in a later release, and the parts of this page that concern it describe the planned behavior.

## Roles and keys

| Role | Where the key is | What it signs | Lifetime |
|---|---|---|---|
| `root` (two keys, either is enough) | two encrypted files on two USB sticks, offline | the `root.json` file that names the keys of every role | 5 years |
| `targets` | an encrypted file on the same two USB sticks, offline | the list of files with the length and the sha256 hash of each | 180 days |
| `snapshot` | a secret in the `release-feed` environment on GitHub | the version numbers and hashes of the metadata files | 7 days |
| `timestamp` | a secret in the `release-feed` environment on GitHub | the version number and hash of the current snapshot | 7 days |

The metadata files are at `https://khaymah.github.io/dhow/updates/`. The archives themselves stay in GitHub Releases, and Dhow accepts one only if its length and hash match what the `targets` key signed. The first `root.json` is embedded in the Dhow binary, and every later change is a chain of `N.root.json` files signed by the old key and the new one.

## What Dhow refuses

When a check fails, Dhow keeps the last trusted state as it was and accepts nothing new. Only the error code is stored.

| Code | Case | What happens |
|---|---|---|
| `FEED_UNREACHABLE` | the connection failed, the server answered with a status other than 200, or it tried to redirect the request | the request is repeated later with a doubling delay, and `Retry-After` is respected up to 24 hours |
| `FEED_SIGNATURE_INVALID` | a wrong signature, a key that is not in the `root` chain, or a hash or length that does not match what was signed | the file is refused and the owner is warned |
| `FEED_EXPIRED` | `timestamp`, `snapshot`, `targets` or `root` has expired | the file is refused, and automatic installs stop |
| `FEED_ROLLBACK` | a version number lower than one Dhow already saw, or a `timestamp` older than the last one seen | the file is refused and the owner is warned |
| `FEED_TOO_LARGE` | a file larger than its limit | the read is cut and the file is refused |
| `FEED_MALFORMED` | a file that does not have the expected shape, or a release file with an extra or a missing field | the file is refused |

The limits: a `timestamp` file up to 16 KiB, a `snapshot` file up to 64 KiB, a `targets` file up to 1 MiB, a release file up to 64 KiB, and 30 seconds for each request. Dhow uses TLS 1.2 at least, and follows no redirects for the metadata files. Downloading an archive follows redirects to the known GitHub hosts only. Dhow refuses internal addresses unless the owner allows them explicitly.

Dhow compares the clock of the machine with the `Date` header of the feed response. If the difference is more than 5 minutes, `doctor` shows a warning that the machine clock is not set correctly.

## What the request reveals

- The IP address the request leaves from, or the proxy address if you use `HTTPS_PROXY`, the time of the request, and the host name in SNI. This tells GitHub that a Dhow instance exists at that address.
- Dhow sends no version number, no identifier of the installed instance, no user count, no cookie and no query string. The `User-Agent` value is the same for every instance: `Dhow`.
- The request is made about every 6 hours. You can switch the check off completely with `DHOW_UPDATE_CHECK=off`.

## The key ceremony

It happens once, on the maintainer machine, before the first public release.

1. Boot the machine from a USB stick with Debian Live, and disconnect the network completely.
2. Run the `dhow-feed` tool from a build you built and reviewed on another machine.
3. Choose a passphrase of 7 random words (diceware) or more. Memorize it, and keep a paper copy in a place other than the one that holds the backup USB stick. Never write it on any disk.
4. Create the keys:

```bash
dhow-feed keys init -out /media/usb/feed-keys
```

5. The command writes the two `root` keys and the `targets` key encrypted with the passphrase (age and scrypt), the `1.root.json` file, the `SHA256SUMS` file, and in the `online/` folder the `snapshot.key` and `timestamp.key` keys.
6. Copy the encrypted files, `1.root.json` and `SHA256SUMS` to two USB sticks: the main one stays with the maintainer, and the backup one in another place. Never copy the encrypted files to a machine that is connected to the internet.
7. Put the content of `online/snapshot.key` in a secret named `FEED_SNAPSHOT_KEY`, and the content of `online/timestamp.key` in a secret named `FEED_TIMESTAMP_KEY`, in the `release-feed` environment. Then delete the `online/` folder from the USB stick.
8. Add `1.root.json` to `internal/updatefeed/root/` with a normal pull request. Until this step, the release gate refuses the test root.

## Signing a release

1. `release.yml` builds the archives, uploads `dhow-release.json` with the release, keeps the `targets.unsigned.json` file as an artifact named `feed-targets`, and prints the list of hashes in the log.
2. Download the artifact on your normal machine, verify `SHA256SUMS` with `cosign verify-blob`, and move the file to a transfer USB stick.
3. Boot from Debian Live without a network, and sign:

```bash
dhow-feed sign-targets -in targets.unsigned.json -key /media/usb/feed-keys/targets.key.age -root /media/usb/feed-keys/1.root.json -out /media/usb/signed
```

4. The tool shows the version and every file with its hash. Compare the list with the `release.yml` log from another device, such as a phone, then type `yes` and the passphrase.
5. Upload the signed `N.targets.json` file to the `tuf-metadata` branch, then run the workflow named Update feed. The workflow signs the snapshot and the timestamp and publishes the site.

`targets` must be renewed at least every 180 days, even when no new release is made. Renew it 30 days before the end of the period:

```bash
dhow-feed sign-targets -renew-from tuf-metadata -key /media/usb/feed-keys/targets.key.age -root /media/usb/feed-keys/1.root.json -out tuf-metadata
```

## Renewal and monitoring

- Every week the workflow named Update feed signs `snapshot` and `timestamp` again, adds their files to the `tuf-metadata` branch, and publishes the site. If it fails, it opens an issue with the label `feed-expiry`.
- Every day the workflow named Feed watch checks how much lifetime each role has left. If less than 48 hours are left for `timestamp` or `snapshot`, it signs again at once and opens an issue. If less than 30 days are left for `targets` or `root`, it opens an issue, because their keys are not online.
- Every day the workflow compares the hash of every archive in `targets` with the `SHA256SUMS` file signed by cosign in the same release. If a hash differs, it opens an issue with the label `feed-mismatch`, which means the signing machine may have been compromised.
- The workflow named Documentation site publishes the docs and the `/updates/` files together, so publishing the docs does not delete the feed, and renewing the `timestamp` does not delete the docs.
- If the update check does not succeed for 3 days, the «About Dhow» page warns you. After the lifetime ends, automatic installs stop.

## When a key is lost

| What happened | What to do |
|---|---|
| a USB stick was lost or broke and nobody took it | copy a new USB stick from the other one, and no key change is needed |
| a USB stick was stolen or may have been copied | replace the `root` and `targets` keys: a `2.root.json` file signed by the old key and the new one, a new `targets` key, and a normal patch release, in the same week |
| the signing machine may have been compromised at signing time | the same replacement, review every `targets.json` since the time of the doubt against the signed `SHA256SUMS`, and announce it if there is a difference |
| the `snapshot` or `timestamp` key leaked | replace it in `root.json` with the offline key, and create new secrets in the environment |
| the passphrase was forgotten and the paper was lost, or both USB sticks were lost | a new root cannot be signed. A release is made with a new embedded root, and the manual upgrade with `get.sh` is announced |

## Manual verification

You can verify any release without Dhow. Download `SHA256SUMS` and `SHA256SUMS.sigstore.json` from the release page, then:

```bash
cosign verify-blob --bundle SHA256SUMS.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/Khaymah/dhow/\.github/workflows/release\.yml@refs/tags/v' \
  SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
```

## Required GitHub settings

| Setting | Value |
|---|---|
| Pages | the source is GitHub Actions |
| the `release-feed` environment | restricted to the `main` branch, with the secrets `FEED_SNAPSHOT_KEY` and `FEED_TIMESTAMP_KEY` |
| the `tuf-metadata` branch | protected from force pushes and deletion, and holding the signed `*.json` files only |

## Reporting a problem

If you see a signed file that does not match what the project published, or Dhow refuses a valid feed, follow the [security advisories page](advisories.md) to report it.
