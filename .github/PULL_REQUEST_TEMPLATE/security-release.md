## Security release

Use this template with `?template=security-release.md` for a pull request that ships a security fix. Process: `docs/en/security/advisories.md`.

## Advisory

- GHSA identifier (draft is fine until the release is out):
- Severity (`low`, `moderate`, `high`, `critical`):
- Affected versions:
- Fixed in version:

## Before the release

- [ ] The GHSA is a private draft, and the fix was written in its private fork or in a branch that is not public
- [ ] The fix has a regression test that fails without it
- [ ] The PR title, description and commit messages do not describe the flaw while the embargo lasts
- [ ] The release carries the `security` label
- [ ] `docs/releases/X.Y.Z.md` and `docs/en/releases/X.Y.Z.md` have a "Security fixes" section
- [ ] `make check` passes
- [ ] The security review of the change is done

## Update feed

- [ ] `Security.Severity` is set to the severity above
- [ ] `Security.Advisories` lists the GHSA identifiers, or is empty on purpose during an embargo

## After the release is available

- [ ] The signed release files and image are published
- [ ] The GHSA is published, with the fixed version and the reporter credited (unless they prefer otherwise)
- [ ] `Security.Advisories` in the feed lists the published GHSA identifiers
- [ ] `docs/security/advisories.md` and `docs/en/security/advisories.md` need no change
