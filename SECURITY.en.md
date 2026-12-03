[العربية](SECURITY.md)

# Security Policy

## Reporting a vulnerability

**Do not open public issues for security problems.**

Report privately through **GitHub Security Advisories** for this repository (Security tab → "Report a vulnerability").

When reporting:
- Include the affected version or commit, the impact, and the steps to reproduce.
- Expect an acknowledgement within 3 business days.
- We aim to agree on a fix and disclosure timeline with you, typically within 90 days. Reporters are credited unless they prefer otherwise.

## Scope

The scope is the Dhow control plane, runner, CLI, official plugins, install artifacts and the docs site.

## Host kernel advisories

Some kernel flaws reach Dhow through the host it runs on. [Kernel security advisories](docs/en/security/kernel-advisories.md) lists them, what Dhow changed, and how to check and protect the host. The first one is CVE-2026-98432 (multipath TCP).

## Security advisories

We publish every security fix through a GitHub Security Advisory. The [Security advisories](docs/en/security/advisories.md) page explains the steps and where to find the advisories.

## Security review

The security review before the first release is internal only. There is no external security audit and no external penetration test. Private reporting through GitHub Security Advisories is the only door for review from outside the project.

## Supported versions

There are no released versions yet, so no version is supported right now.

| Version | Support |
|---|---|
| Latest minor release | Receives patch releases, including security fixes |
| Older minor releases | Receive no patch releases. They get a security fix by updating to the latest minor release |

This rule applies until 3 months after version 1.0.0, and then we review it. We add version numbers to the table when the first release ships.
