# Security Policy

## Supported versions

Security fixes are made on the `main` branch and included in the next release. Older releases are not patched.

## Reporting a vulnerability

Please **do not** open a public issue for security problems.

Report vulnerabilities privately through [GitHub private vulnerability reporting](https://github.com/gihwanJang/kube-dynamic-dns/security/advisories/new). Include:

- a description of the issue and its impact,
- steps to reproduce or a proof of concept,
- the affected version or commit.

The maintainers aim to acknowledge a report within 3 business days and to agree on a disclosure timeline with the reporter. Fixed issues are published as GitHub security advisories.

## Handling secrets

kube-dynamic-dns handles DNS provider credentials and admin passwords. Never include real credentials in issues, pull requests, logs, or test fixtures.
