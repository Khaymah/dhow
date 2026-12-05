[العربية](../community.md)

# Community and support

The Dhow community has three channels only, all on GitHub: **Discussions** for questions, **Issues** for bugs and requests, and **Security Advisories** for security problems. There is no chat server, no forum and no mailing list.

## Where to go

| What you have | Channel |
|---|---|
| A question about usage or installation, or an idea that needs discussion | [GitHub Discussions](https://github.com/Khaymah/dhow/discussions) |
| A bug in Dhow | An [issue](https://github.com/Khaymah/dhow/issues/new/choose) with the "Bug report" form |
| A feature request | An [issue](https://github.com/Khaymah/dhow/issues/new/choose) with the "Feature request" form |
| A security problem | [SECURITY.en.md](../../SECURITY.en.md): a private report through GitHub Security Advisories, never a public issue |
| Abusive behavior in the community | The [Code of Conduct](../../.github/CODE_OF_CONDUCT.md) |

Before you ask or report, search the [FAQ](faq.md) and [Troubleshooting](install/troubleshooting.md). The answer may be there.

## What to include in a report

The "Bug report" form asks for this information. The more precise it is, the faster the fix:

- **Version:** the output of `dhow-server version`, or the version on the **About** page.
- **Install method:** the binary with systemd, Docker Compose, or the interactive installer.
- **Operating system.**
- **What happened, and what you expected.**
- **Steps to reproduce.**
- **Logs**, only the lines related to the problem.

**Never paste secrets, tokens, keys, passwords or internal hostnames** in an issue or a discussion. Issues are public and everyone can see them. Replace every sensitive value with `REDACTED` before you paste.

## When to expect a reply

The project has one maintainer for now. So replies are **best effort, usually within a few working days**. We do not promise a fixed time, and replies may be slower on holidays.

Security reports have clearer times in the [security policy](../../SECURITY.en.md): we acknowledge a report within 3 business days, and we aim to agree with you on a fix and a disclosure timeline, typically within 90 days.

## Contributing

We welcome contributions to code, documentation and translation. Read the [contributing guide](../../CONTRIBUTING.en.md) first: it covers commit sign-off, the rules for the Arabic and English documentation, and what we check before merging.

## Code of Conduct

In all project spaces we follow the [Code of Conduct](../../.github/CODE_OF_CONDUCT.md), adapted from Contributor Covenant 2.1. It explains the expected behavior, how to report abusive behavior, and the consequences.
