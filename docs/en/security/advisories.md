[العربية](../../security/advisories.md)

# Security advisories

Dhow publishes every security fix through one GitHub Security Advisory (GHSA) that names the release containing the fix. This page explains how we prepare an advisory, when we publish it, and where you can learn that a release carries a security fix.

The only channel is GitHub. There is no security mailing list and no separate advisories site.

## Where to find advisories

- **The Security tab of the repository:** the Advisories page lists every published advisory. Watch the repository in your GitHub notification settings to receive new ones.
- **The update feed:** every release in it carries the `Security` field. The feed is built as part of the safe-upgrade work, and your release may not have it yet.
- **Release notes:** the "Security fixes" section of each release summary states what changed.
- **Kernel advisories:** flaws that reach Dhow through the host kernel have their own page, [Kernel security advisories](kernel-advisories.md).

## The Security field in the update feed

Every release in the feed carries this field:

```json
{"Security": {"Severity": "none", "Advisories": []}}
```

| Value | Meaning |
|---|---|
| `Severity` | Severity of the fix: `none`, `low`, `moderate`, `high` or `critical` |
| `Advisories` | The GHSA identifiers tied to the release. The list may be empty until the announcement date |

An empty list with a severity above `none` means the release carries a fix that is not announced yet. We state the severity without details until we publish the advisory.

## Announcement steps

The project maintainer follows these steps for every confirmed vulnerability:

1. **Private draft.** A GHSA is created as a draft. Only the maintainers and the reporter can see it.
2. **Fix in a private fork.** The fix is written in a private fork that GitHub opens from the draft. It does not appear in the public repository.
3. **Patch release.** The fix ships in a patch release, with signed files and a signed image.
4. **Publish the GHSA.** We publish the advisory after the release is available, not before, so an attacker does not learn of the flaw before the fix exists.
5. **Credit the reporter.** We name the reporter, unless they prefer otherwise.

The full checklist for a security release is in the [`security-release`](../../../.github/PULL_REQUEST_TEMPLATE/security-release.md) template.

## Embargo

Between creating the draft and publishing the advisory, we do not reveal details of the flaw. During this period:

- The GHSA stays a private draft.
- The feed carries the severity, and the `Advisories` list is empty.
- The release notes do not describe the flaw.

When the advisory is published, the GHSA identifiers are added to the `Advisories` field.

## What we do not promise

- **No external review.** The security review before the first release is internal only. There is no external audit or penetration test (ADR-0120). Private reporting through GHSA is the only door for eyes outside the project.
- **No guaranteed fix time.** We have not set a deadline for shipping a fix. The only commitment is to acknowledge a report within 3 business days, as in the [security policy](../../../SECURITY.en.md).

## More

- [Security policy](../../../SECURITY.en.md): how to report a vulnerability, and the supported versions.
- [Security model](../security-model.md).
