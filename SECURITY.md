# Security Policy

## Supported versions

Only the latest minor release line is supported. Older tags receive fixes on a
best-effort basis if the fix is trivial; otherwise upgrade.

| Version | Supported          |
| ------- | ------------------ |
| `0.1.x` | :white_check_mark: |
| `< 0.1` | :x:                |

## Reporting a vulnerability

Report privately through
[GitHub Security Advisories](https://github.com/astrateam-net/aios-vault/security/advisories/new).
Please do not open a public issue for a vulnerability.

Expect an acknowledgement within a few days. Once a fix is released the advisory
is published with credit, unless you ask otherwise.

## Scope

`aios-vault` manages Infisical Agent Vault session tokens, SSH commit-signing
keys, and transparent CLI wrappers. Any defect that leaks a session token or
credential on `argv`, `stdout`, or world-readable files, fails open instead of
closed when a session token is missing, or routes credentials to the wrong host
is in scope.
