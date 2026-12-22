# aios-vault

Cross-platform Go library and multicall CLI wrapper that runs coding agents
(`claude`, `codex`, `agy`, `kimi`, ...) under isolated per-agent
[Infisical Agent Vault](https://infisical.com/docs/documentation/platform/agent-vault/overview)
sessions and Git / GitLab / GitHub identities on **macOS**, **Linux**, and
**Windows**.

## What it does

- **Transparent multicall wrappers:** one static Go binary (`aios-vault`) with
  symlinks on macOS/Linux (or hardlinks/shims on Windows) for each agent CLI
  plus an isolated org-aware `gh` shim.
- **Zero stdout interference:** uses native `syscall.Exec` on Unix (and
  signal-forwarding `os/exec` on Windows) and writes wrapper errors strictly to
  `stderr`, keeping stdio protocols such as ACP (`kimi acp`, `agy acp`) and
  Claude Code stdin delivery intact.
- **Per-agent identities:** generates isolated `gitconfig`, `gitconfig-github`
  (remote-aware `includeIf` switching for GitHub App bot identities),
  `glab/config.yml`, and `gh/config.yml` without modifying the user's personal
  shell environment.
- **Pluggable token storage:** supports OS keyrings (macOS Keychain, Windows
  Credential Manager, Linux Secret Service) via `go-keyring` as well as
  mode-`0600` files (including Coder/systemd tmpfs paths).
- **Delegated session lifecycle (`sync` / `revoke` / `status`):** mints and
  rotates `onBehalfOf` Agent Vault sessions and fetches signing-only Ed25519
  keys through the official Infisical Go SDK.

## Install

```sh
mise use ubi:astrateam-net/aios-vault
```

or download a release archive from
[Releases](https://github.com/astrateam-net/aios-vault/releases).

## Configuration

Default path: `$AIOS_VAULT_CONFIG` or `$XDG_CONFIG_HOME/aios-vault/config.yaml`.

```yaml
version: 1
proxy_address: "10.2.130.254:17323"
infisical_domain: "https://vlt.astrateam.net"
ca_fingerprint: "SHA256:..."

store:
  backend: keyring # or "file"

gitlab:
  host: code.astrateam.net
  ssh_host: git.astrateam.net

github:
  host: github.com
  default_org: my-org
  orgs:
    my-org:
      api_placeholder: __AV_GH_MY_ORG__
      git_basic_placeholder: __AV_GH_BASIC_MY_ORG__

sync:
  project_id: "<agent-vault-project-id>"
  session_ttl: "720h"
  signing_keys:
    project_id: "<secrets-project-id>"
    environment: prod
    secret_path: /gitlab/signing-keys

agents:
  claude:
    binary: /opt/homebrew/bin/claude
    bundle: claude
    on_behalf_of: claude@ai.example.com
    infisical_prefix: CLAUDE
    git_name: Claude
    git_email: claude@ai.example.com
    github_git_name: "svc-claude-ai[bot]"
    github_git_email: "12345+svc-claude-ai[bot]@users.noreply.github.com"
    extra_env:
      AI_AGENT: "1"
```

## Usage

```sh
# Mint per-agent sessions, pull signing keys, generate identities, install shims
aios-vault sync

# Generate identities and install shims without minting sessions
aios-vault apply

# Inspect configured agents, tokens, and session expiry
aios-vault status

# Revoke active sessions and clear local tokens
aios-vault revoke

# Launch explicitly (or simply invoke `claude`, `codex`, `agy`, `kimi`)
aios-vault run claude -- --help
```

## Library packages

All packages are importable as a Go library under
`github.com/astrateam-net/aios-vault`:

| Package     | Responsibility                                                                  |
| ----------- | ------------------------------------------------------------------------------- |
| `config`    | Versioned YAML schema, XDG defaults, and validation                             |
| `store`     | `TokenStore` interface (`FileStore`, `KeyringStore`, per-agent file overrides)  |
| `vault`     | Infisical SDK `Backend`, `Sync`/`Revoke` session lifecycle, signing-key sync    |
| `identity`  | Extensible `Generator` interface (`GitGenerator`, `GitLabGenerator`, `GitHub`)  |
| `ghrouter`  | GitHub org routing from `gh` CLI arguments and `git remote` URLs                |
| `launcher`  | Cross-platform `Executor` (`syscall.Exec` / Windows `os/exec`) and env assembly |
| `installer` | Cross-platform multicall shim installation (symlinks / Windows hardlinks)       |

## Development

```sh
mise install
mise run gate     # vet, lint, test — what CI runs
```

`hk` gates commits and pushes; bypass a single command with `HK=0 git commit`.
