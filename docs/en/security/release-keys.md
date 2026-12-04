[العربية](../../security/release-keys.md)

# Release keys and the update feed

Dhow checks updates through a signed update feed that follows the TUF standard. This page explains who holds the signing keys, how they are created, what Dhow does when a check fails, and how you can verify a release yourself.

The goal is that whoever controls GitHub Pages, or your network, cannot push Dhow into downloading a file the maintainer did not sign.

Note: signing, publishing and verification are ready in the repository. The update check in the web app arrives in a later release, and the parts of this page that concern it describe the planned behavior.

## Roles and keys

| Role | Where the key is | What it signs | Lifetime |
|---|---|---|---|
| `root` (3 keys, two must sign) | 3 encrypted files on 3 USB sticks, each with its own passphrase, offline | the `root.json` file that names the keys of every role | 5 years |
| `targets` | an encrypted file on the maintainer USB stick, with its own passphrase, offline | the list of files with the length and the sha256 hash of each | 180 days |
| `snapshot` | a secret in the `release-feed` environment on GitHub | the version numbers and hashes of the metadata files | 7 days |
| `timestamp` | a secret in the `release-feed` environment on GitHub | the version number and hash of the current snapshot | 7 days |

The metadata files are at `https://khaymah.github.io/dhow/updates/`. The archives themselves stay in GitHub Releases, and Dhow accepts one only if its length and hash match what the `targets` key signed. The first `root.json` is embedded in the Dhow binary, and every later change is a chain of `N.root.json` files signed by enough of the old `root` keys and enough of the new ones.

A routine release needs only the `targets` key. The `root` keys are used only to change `root.json`, so their USB sticks stay in a safe.

## What Dhow refuses

When a check fails, Dhow keeps the last trusted state as it was and accepts nothing new. Only the error code is stored.

| Code | Case | What happens |
|---|---|---|
| `FEED_UNREACHABLE` | the connection failed, the server answered with a status other than 200, or it tried to redirect the request | the request is repeated later with a doubling delay, and `Retry-After` is respected up to 24 hours |
| `FEED_SIGNATURE_INVALID` | a wrong signature, a key that is not in the `root` chain, or a hash or length that does not match what was signed | the file is refused and the owner is warned |
| `FEED_EXPIRED` | `timestamp`, `snapshot`, `targets` or `root` has expired | the file is refused, and automatic installs stop |
| `FEED_ROLLBACK` | a version number lower than one Dhow already saw, or a feed that does not serve a `root` file Dhow saw before | the file is refused and the owner is warned |
| `FEED_TOO_LARGE` | a file larger than its limit | the read is cut and the file is refused |
| `FEED_MALFORMED` | a file that does not have the expected shape, or a release file with an extra or a missing field | the file is refused |

The limits: a `timestamp` file up to 16 KiB, a `snapshot` file up to 64 KiB, a `targets` file up to 1 MiB, a release file up to 64 KiB, and 30 seconds for each request. Dhow uses TLS 1.2 at least, and follows no redirects for the metadata files. Downloading an archive follows redirects to the known GitHub hosts only. Dhow refuses internal addresses unless the owner allows them explicitly.

Dhow always starts from the root embedded in its binary, and follows the chain of `N.root.json` files for up to 256 changes. The stored state carries no root, only the hash of the embedded root. If a release ships a new embedded root, the old state is discarded and Dhow starts again with the new root. The updater seals the state with a MAC whose key is a secret from the server, so a state that someone changed is not accepted.

Dhow refuses a `timestamp` or `snapshot` that lives more than 10 days from now, a `targets` file that lives more than 210 days, and any version number above 2147483647. Dhow takes the time as the larger of the machine clock and the last verification time, so setting the clock back does not keep an expired file alive. Dhow accepts a release only if its image repository is `ghcr.io/khaymah/dhow`.

If the `timestamp` key changes in a new `root`, Dhow starts counting `timestamp` and `snapshot` again. If the `snapshot` key changes, it starts counting `snapshot` and `targets` again. This way Dhow recovers when an attacker who holds a leaked key planted a file with a very large number, once the key is changed in `root`.

Dhow compares the clock of the machine with the `Date` header of the feed response. If the difference is more than 5 minutes, `doctor` shows a warning that the machine clock is not set correctly.

## What the request reveals

- The IP address the request leaves from, or the proxy address if you use `HTTPS_PROXY`, the time of the request, and the host name in SNI. This tells GitHub that a Dhow instance exists at that address.
- Dhow sends no version number, no identifier of the installed instance, no user count, no cookie and no query string. The `User-Agent` value is the same for every instance: `Dhow`.
- The request is made about every 6 hours. You can switch the check off completely with `DHOW_UPDATE_CHECK=off`.

## The key ceremony

It happens once, on the maintainer machine, before the first public release.

1. Boot the machine from a USB stick with Debian Live, and disconnect the network completely.
2. Run the `dhow-feed` tool from a build you built and reviewed on another machine.
3. Prepare 4 different passphrases, each of 7 different words or more from the word list built into the tool (2048 words), which the `dhow-feed keys passphrase` command makes at random: one for each of the three `root` keys, and one for the `targets` key. The command refuses a passphrase with a word that is not in the list, a passphrase whose words repeat, or one used for two keys. It also refuses two folders that point to the same place, even if one of them is a symbolic link. Memorize each passphrase, and keep a paper copy of it in a place other than the one that holds the USB stick of its key. Never write it on any disk.
4. Plug in 4 USB sticks: one for each `root` key, and one for the maintainer that holds the `targets` key and the other keys. Then create the keys, and the command asks for the passphrase of each key in order:

```bash
dhow-feed keys init \
  -out /media/usb-main/feed-keys \
  -root-dirs /media/usb-a/root,/media/usb-b/root,/media/usb-c/root \
  -root-threshold 2
```

5. The command writes into the folder of each of the three USB sticks a `1.root.json` file, a `SHA256SUMS` file and one `root` key encrypted with a passphrase (age and scrypt). It writes into the maintainer folder the encrypted `targets` key, the `1.root.json` file, the `SHA256SUMS` file, a `public-keys.txt` file with the public keys, and in the `online/` folder the `snapshot.key` and `timestamp.key` keys. The tool refuses a `root` signing threshold below 2 in a real root.
6. Keep each of the three USB sticks with a different person or in a different place, and never copy the encrypted files to a machine that is connected to the internet. Any two of them are enough to change `root.json`, so losing one does not stop the work, and no one holds the power alone.
7. Put the content of `online/snapshot.key` in a secret named `FEED_SNAPSHOT_KEY`, and the content of `online/timestamp.key` in a secret named `FEED_TIMESTAMP_KEY`, in the `release-feed` environment. Then delete the `online/` folder from the USB stick.
8. Add `1.root.json` to `internal/updatefeed/root/` with a normal pull request. Until this step, the release gate refuses the test root. The gate checks that the root is signed by its own threshold of keys, and that it does not use the known key ids of the test root, whatever the test marker holds.

## Signing a release

1. `release.yml` builds the archives, uploads `dhow-release.json` with the release, keeps the `targets.unsigned.json` file as an artifact named `feed-targets`, and prints the list of hashes in the log.
2. Download the artifact on your normal machine, verify `SHA256SUMS` with `cosign verify-blob`, and move the file to a transfer USB stick.
3. Boot from Debian Live without a network, and sign:

```bash
dhow-feed sign-targets -in targets.unsigned.json -release dhow-release.json -previous tuf-metadata -expect-version 1 -key /media/usb/feed-keys/targets.key.age -root /media/usb/feed-keys/1.root.json -out /media/usb/signed
```

4. On another device, read the targets version published now at `https://khaymah.github.io/dhow/updates/`, and pass it in `-expect-version` (0 for the first release). The tool refuses to work if the targets in `tuf-metadata` have a different version, so no one can sign on a stale, truncated or empty base. The tool checks that the earlier targets in `tuf-metadata` are signed by the `targets` key of the root, and that the new targets keep every earlier file as it was. Then it shows the version and the added files with their hashes, and the decoded content of `dhow-release.json`: the image repository and digest, every archive with its platform and hash, the kind of release, the version required before the upgrade, the schema floor, and the security information. It also checks that the hash of `dhow-release.json` is the one in the targets. Compare the list with the `release.yml` log from another device, such as a phone, then type `yes` and the passphrase.
5. Upload the signed `N.targets.json` file to the `tuf-metadata` branch, then run the workflow named Update feed. The workflow signs the snapshot and the timestamp and publishes the site.

`targets` must be renewed at least every 180 days, even when no new release is made. Renew it 30 days before the end of the period. The command adds and changes no file, and it refuses to work if the tool cannot verify the earlier targets:

```bash
dhow-feed sign-targets -renew-from tuf-metadata -expect-version 1 -key /media/usb/feed-keys/targets.key.age -root /media/usb/feed-keys/1.root.json -out tuf-metadata
```

## Renewal and monitoring

- Every 3 days the workflow named Update feed signs `snapshot` and `timestamp` again, adds their files to the `tuf-metadata` branch, and publishes the site. If it fails, it opens an issue with the label `feed-expiry`.
- Every day the workflow named Feed watch checks how much lifetime each role has left. If less than 48 hours are left for `timestamp` or `snapshot`, it signs again at once and opens an issue. If less than 30 days are left for `targets` or `root`, it opens an issue, because their keys are not online.
- Every day the workflow compares the hash of every archive in `targets` with the `SHA256SUMS` file signed by cosign in the same release, and any name in `SHA256SUMS` that is not in `targets`. If a hash differs, it opens an issue with the label `feed-mismatch`, which means the signing machine may have been compromised.
- The workflow named Update feed builds the signing tool in a job that holds no secret, and verifies the modules. Then the job that holds the `snapshot` and `timestamp` keys runs the resulting file after checking its hash, and runs no code from the repository checkout. It writes the two keys to files with 0600 permissions and deletes them after signing. The job refuses to work on any branch other than `main`.
- Every day the workflow named Feed watch fetches the feed from the published site `https://khaymah.github.io/dhow/updates/` and compares it with the `tuf-metadata` branch. If they differ, or the live copy does not verify, it opens an issue with the label `feed-live`. It opens an issue with the label `feed-watch` if any step of the daily check fails.
- Every day the workflow checks the cosign signature of every image in the signed release files, using the image repository and digest as `targets` signed them, and compares the archives of `dhow-release.json` with the signed `SHA256SUMS` in both directions.
- The workflow named Documentation site publishes the docs and the `/updates/` files together, so publishing the docs does not delete the feed, and renewing the `timestamp` does not delete the docs.
- If the update check does not succeed for 3 days, the «About Dhow» page warns you. After the lifetime ends, automatic installs stop.

## When a key is lost

| What happened | What to do |
|---|---|
| a USB stick was lost or broke and nobody took it | copy a new USB stick from the other one, and no key change is needed |
| a USB stick of the three was stolen or may have been copied | one key is not enough to change `root`, but replace the three keys as a precaution with the `keys rotate-root` command, signed by two of the old ones, replace the `targets` key with the `-new-targets-key` option if it was with it, and make a normal patch release in the same week |
| the signing machine may have been compromised at signing time | the same replacement, review every `targets.json` since the time of the doubt against the signed `SHA256SUMS`, and announce it if there is a difference |
| the `snapshot` or `timestamp` key leaked | a new `root` that names a new key is needed, signed by two `root` keys, with new secrets in the environment. Dhow recovers by itself from any file with a large number planted by the owner of the leaked key. The `keys rotate-root` command replaces the key with the `-new-timestamp-key` or `-new-snapshot-key` option, and then you upload `N+1.root.json` as in the next section |
| the passphrases of two keys were forgotten, or two `root` keys were lost | a new root cannot be signed. A release is made with a new embedded root, and the manual upgrade with `get.sh` is announced |

## Changing the root keys

The `keys rotate-root` command replaces the `root` keys and builds the `N+1.root.json` file. To sign it, it needs the number of old keys that the current root requires, and the number of new keys that the new root requires. Run it on the machine without a network, with at least two of the old USB sticks:

```bash
dhow-feed keys rotate-root \
  -root /media/usb-a/root/1.root.json \
  -key-files /media/usb-a/root/root-1.key.age,/media/usb-c/root/root-3.key.age \
  -new-root-dirs /media/new-a/root,/media/new-b/root,/media/new-c/root \
  -out /media/usb-main/signed
```

To replace one of the online keys, keep the root keys and name the new key file:

```bash
dhow-feed keys rotate-root \
  -root /media/usb-a/root/1.root.json \
  -key-files /media/usb-a/root/root-1.key.age,/media/usb-c/root/root-3.key.age \
  -new-timestamp-key /media/usb-main/signed/online/timestamp.key \
  -out /media/usb-main/signed
```

The available options are `-new-timestamp-key` and `-new-snapshot-key` (the key is written to the file you name, to be put in the environment secret and then deleted), and `-new-targets-key` (written encrypted with a new passphrase). After you replace the `targets` key, renew the targets with the new key before you sign the `snapshot`.

Upload `N+1.root.json` to the `tuf-metadata` branch and run Update feed, then add it to `internal/updatefeed/root/` in a later release so it becomes the embedded root.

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
| the `release-feed` environment | restricted to the `main` branch in Deployment branches, with the secrets `FEED_SNAPSHOT_KEY` and `FEED_TIMESTAMP_KEY`, and a required reviewer is recommended |
| the `github-pages` environment | restricted to the `main` branch in Deployment branches |
| the `tuf-metadata` branch | protected by a ruleset: it blocks force pushes and deletion, allows pushes only for the maintainer and `github-actions`, and holds the signed `*.json` files only |

## Reporting a problem

If you see a signed file that does not match what the project published, or Dhow refuses a valid feed, follow the [security advisories page](advisories.md) to report it.
