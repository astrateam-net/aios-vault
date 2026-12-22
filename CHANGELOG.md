# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Cross-platform Go library (`config`, `store`, `vault`, `identity`, `ghrouter`,
  `launcher`, `installer`) and multicall CLI `aios-vault` for Linux, macOS, and
  Windows.
- Transparent per-agent execution through `infisical av run` with native
  `syscall.Exec` on Unix and signal-forwarding process execution on Windows.
- Isolated per-agent Git, GitLab (`glab`), and multi-org GitHub (`gh`)
  identities with SSH commit signing and remote-aware GitHub bot identity
  switching.
- Pluggable token storage (`keyring` via OS keychain / credential manager and
  `file` mode `0600`).
- Infisical Agent Vault session lifecycle (`sync`, `status`, `revoke`) with
  `onBehalfOf` delegation and Ed25519 commit-signing key sync.
