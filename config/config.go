// Package config defines the YAML configuration schema, defaults, and
// validation for aios-vault.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/adrg/xdg"
	"go.yaml.in/yaml/v3"
)

const (
	// CurrentVersion is the current configuration schema version.
	CurrentVersion = 1

	// DefaultTokenPlaceholder is the default sentinel token replaced by the
	// Agent Vault proxy at the network boundary.
	DefaultTokenPlaceholder = "agent-vault-placeholder"

	// DefaultKeyringService is the default OS keyring service name.
	DefaultKeyringService = "aios-vault"

	// DefaultSessionTTL is the default lifetime for synced Agent Vault sessions.
	DefaultSessionTTL = "720h"
)

var (
	agentNameRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	envKeyRE      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	orgNameRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
	fingerprintRE = regexp.MustCompile(`^(SHA256:)?[0-9A-Fa-f:]{64,95}$`)
)

// Config is the root configuration for aios-vault.
type Config struct {
	Version           int                    `yaml:"version"`
	ProxyAddress      string                 `yaml:"proxy_address"`
	InfisicalDomain   string                 `yaml:"infisical_domain,omitempty"`
	CAFingerprint     string                 `yaml:"ca_fingerprint,omitempty"`
	NoProxy           []string               `yaml:"no_proxy,omitempty"`
	DisableSkills     bool                   `yaml:"disable_skills,omitempty"`
	DisableMCPServers *bool                  `yaml:"disable_mcp_servers,omitempty"`
	InfisicalBinary   string                 `yaml:"infisical_binary,omitempty"`
	WrapperDir        string                 `yaml:"wrapper_dir,omitempty"`
	DataDir           string                 `yaml:"data_dir,omitempty"`
	StateDir          string                 `yaml:"state_dir,omitempty"`
	Store             StoreConfig            `yaml:"store,omitempty"`
	GitLab            GitLabConfig           `yaml:"gitlab,omitempty"`
	GitHub            GitHubConfig           `yaml:"github,omitempty"`
	Sync              SyncConfig             `yaml:"sync,omitempty"`
	Agents            map[string]AgentConfig `yaml:"agents"`
}

// StoreConfig selects where Agent Vault session tokens are stored locally.
type StoreConfig struct {
	// Backend is either "file" or "keyring". Defaults to "file".
	Backend string `yaml:"backend,omitempty"`
	// Service is the OS keyring service name when Backend is "keyring".
	Service string `yaml:"service,omitempty"`
}

// GitLabConfig configures per-agent GitLab HTTPS rewriting and glab isolation.
type GitLabConfig struct {
	Host             string `yaml:"host,omitempty"`
	SSHHost          string `yaml:"ssh_host,omitempty"`
	TokenPlaceholder string `yaml:"token_placeholder,omitempty"`
}

// GitHubConfig configures multi-org GitHub App proxy placeholders and gh routing.
type GitHubConfig struct {
	Host       string                     `yaml:"host,omitempty"`
	Binary     string                     `yaml:"binary,omitempty"`
	DefaultOrg string                     `yaml:"default_org,omitempty"`
	Orgs       map[string]GitHubOrgConfig `yaml:"orgs,omitempty"`
}

// GitHubOrgConfig holds the Agent Vault header substitution placeholders for
// one GitHub organization or user login.
type GitHubOrgConfig struct {
	APIPlaceholder      string `yaml:"api_placeholder"`
	GitBasicPlaceholder string `yaml:"git_basic_placeholder"`
}

// SyncConfig configures Infisical Agent Vault session minting and signing-key
// retrieval for `aios-vault sync` and `aios-vault revoke`.
type SyncConfig struct {
	ProjectID   string                `yaml:"project_id,omitempty"`
	SessionTTL  string                `yaml:"session_ttl,omitempty"`
	LabelPrefix string                `yaml:"label_prefix,omitempty"`
	Auth        ProvisionerAuthConfig `yaml:"auth,omitempty"`
	SigningKeys SigningKeysConfig     `yaml:"signing_keys,omitempty"`
}

// ProvisionerAuthConfig tells `aios-vault sync` how to obtain Universal Auth
// credentials for the Infisical machine identity that mints onBehalfOf sessions.
type ProvisionerAuthConfig struct {
	ClientIDEnv      string              `yaml:"client_id_env,omitempty"`
	ClientSecretEnv  string              `yaml:"client_secret_env,omitempty"`
	ClientIDFile     string              `yaml:"client_id_file,omitempty"`
	ClientSecretFile string              `yaml:"client_secret_file,omitempty"`
	FromCLI          *CLISecretSourceCfg `yaml:"from_cli,omitempty"`
}

// CLISecretSourceCfg fetches Universal Auth credentials in memory via an
// already authenticated `infisical` CLI session, avoiding writing provisioner
// secrets to disk on personal workstations.
type CLISecretSourceCfg struct {
	ProjectID       string `yaml:"project_id"`
	Environment     string `yaml:"environment"`
	SecretPath      string `yaml:"secret_path"`
	ClientIDKey     string `yaml:"client_id_key,omitempty"`
	ClientSecretKey string `yaml:"client_secret_key,omitempty"`
}

// SigningKeysConfig tells `aios-vault sync` where to fetch per-agent SSH
// commit-signing keys in Infisical Secret Manager.
type SigningKeysConfig struct {
	ProjectID   string `yaml:"project_id,omitempty"`
	Environment string `yaml:"environment,omitempty"`
	SecretPath  string `yaml:"secret_path,omitempty"`
}

// AgentConfig defines one wrapped agent CLI and its isolated identities.
type AgentConfig struct {
	Binary          string            `yaml:"binary"`
	Bundle          string            `yaml:"bundle,omitempty"`
	OnBehalfOf      string            `yaml:"on_behalf_of,omitempty"`
	TokenFile       string            `yaml:"token_file,omitempty"`
	SigningKeyFile  string            `yaml:"signing_key_file,omitempty"`
	InfisicalPrefix string            `yaml:"infisical_prefix,omitempty"`
	GitName         string            `yaml:"git_name"`
	GitEmail        string            `yaml:"git_email"`
	GitHubGitName   string            `yaml:"github_git_name,omitempty"`
	GitHubGitEmail  string            `yaml:"github_git_email,omitempty"`
	GitHubGPGSign   bool              `yaml:"github_gpgsign,omitempty"`
	ExtraEnv        map[string]string `yaml:"extra_env,omitempty"`
}

// DefaultConfigPath returns the platform-appropriate default configuration path.
func DefaultConfigPath() string {
	if env := strings.TrimSpace(os.Getenv("AIOS_VAULT_CONFIG")); env != "" {
		return env
	}
	return filepath.Join(defaultConfigHome(), "aios-vault", "config.yaml")
}

// DefaultWrapperDir returns the platform-appropriate directory for installed
// multicall wrappers.
func DefaultWrapperDir() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(xdg.DataHome, "aios-vault", "bin")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(defaultDataHome(), "aios-vault", "bin")
	}
	return filepath.Join(home, ".local", "bin")
}

func defaultConfigHome() string {
	if env := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); env != "" {
		return env
	}
	if runtime.GOOS != "windows" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, ".config")
		}
	}
	return xdg.ConfigHome
}

func defaultDataHome() string {
	if env := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); env != "" {
		return env
	}
	if runtime.GOOS != "windows" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, ".local", "share")
		}
	}
	return xdg.DataHome
}

func defaultStateHome() string {
	if env := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); env != "" {
		return env
	}
	if runtime.GOOS != "windows" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, ".local", "state")
		}
	}
	return xdg.StateHome
}

// Load reads, parses, normalizes, and validates the configuration at path.
func Load(path string) (*Config, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultConfigPath()
	}
	data, err := os.ReadFile(path) //nolint:gosec // path is caller-configured
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	cfg, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	return cfg, nil
}

// Parse unmarshals YAML configuration bytes, applies defaults, and validates.
func Parse(data []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal yaml: %w", err)
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Normalize fills in default values and expands ~ prefixes on paths.
func (c *Config) Normalize() {
	if c.Version == 0 {
		c.Version = CurrentVersion
	}
	if c.DisableMCPServers == nil {
		v := true
		c.DisableMCPServers = &v
	}
	if c.InfisicalBinary == "" {
		c.InfisicalBinary = "infisical"
	}
	if c.WrapperDir == "" {
		c.WrapperDir = DefaultWrapperDir()
	}
	if c.DataDir == "" {
		c.DataDir = filepath.Join(defaultDataHome(), "aios-vault")
	}
	if c.StateDir == "" {
		c.StateDir = filepath.Join(defaultStateHome(), "aios-vault")
	}
	c.WrapperDir = expandHome(c.WrapperDir)
	c.DataDir = expandHome(c.DataDir)
	c.StateDir = expandHome(c.StateDir)
	c.InfisicalBinary = expandHome(c.InfisicalBinary)

	if c.Store.Backend == "" {
		c.Store.Backend = "file"
	}
	if c.Store.Service == "" {
		c.Store.Service = DefaultKeyringService
	}
	if c.GitLab.TokenPlaceholder == "" {
		c.GitLab.TokenPlaceholder = DefaultTokenPlaceholder
	}
	if c.GitHub.Host == "" && len(c.GitHub.Orgs) > 0 {
		c.GitHub.Host = "github.com"
	}
	c.GitHub.Binary = expandHome(c.GitHub.Binary)

	if c.Sync.SessionTTL == "" {
		c.Sync.SessionTTL = DefaultSessionTTL
	}
	if c.Sync.Auth.ClientIDEnv == "" {
		c.Sync.Auth.ClientIDEnv = "INFISICAL_UNIVERSAL_AUTH_CLIENT_ID"
	}
	if c.Sync.Auth.ClientSecretEnv == "" {
		c.Sync.Auth.ClientSecretEnv = "INFISICAL_UNIVERSAL_AUTH_CLIENT_SECRET"
	}
	c.Sync.Auth.ClientIDFile = expandHome(c.Sync.Auth.ClientIDFile)
	c.Sync.Auth.ClientSecretFile = expandHome(c.Sync.Auth.ClientSecretFile)
	if c.Sync.Auth.FromCLI != nil {
		if c.Sync.Auth.FromCLI.ClientIDKey == "" {
			c.Sync.Auth.FromCLI.ClientIDKey = "INFISICAL_UNIVERSAL_AUTH_CLIENT_ID"
		}
		if c.Sync.Auth.FromCLI.ClientSecretKey == "" {
			c.Sync.Auth.FromCLI.ClientSecretKey = "INFISICAL_UNIVERSAL_AUTH_CLIENT_SECRET"
		}
		if c.Sync.Auth.FromCLI.Environment == "" {
			c.Sync.Auth.FromCLI.Environment = "prod"
		}
	}
	if c.Sync.SigningKeys.Environment == "" {
		c.Sync.SigningKeys.Environment = "prod"
	}
	if c.Sync.SigningKeys.SecretPath == "" {
		c.Sync.SigningKeys.SecretPath = "/gitlab/signing-keys"
	}

	for name := range c.Agents {
		a := c.Agents[name]
		a.Binary = expandHome(a.Binary)
		a.TokenFile = expandHome(a.TokenFile)
		a.SigningKeyFile = expandHome(a.SigningKeyFile)
		if a.Bundle == "" {
			a.Bundle = name
		}
		c.Agents[name] = a
	}
}

// Validate checks every configuration field and returns a descriptive error if
// any invariant is violated.
func (c *Config) Validate() error {
	if c.Version != CurrentVersion {
		return fmt.Errorf("unsupported config version %d (expected %d)", c.Version, CurrentVersion)
	}
	if err := validateHostPort(c.ProxyAddress); err != nil {
		return fmt.Errorf("invalid proxy_address: %w", err)
	}
	if c.InfisicalDomain != "" {
		u, err := url.Parse(c.InfisicalDomain)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("invalid infisical_domain %q: must be an http(s) URL", c.InfisicalDomain)
		}
	}
	if c.CAFingerprint != "" && !fingerprintRE.MatchString(c.CAFingerprint) {
		return fmt.Errorf("invalid ca_fingerprint %q: expected SHA256 hex/colon fingerprint", c.CAFingerprint)
	}
	switch c.Store.Backend {
	case "file", "keyring":
	default:
		return fmt.Errorf("invalid store.backend %q: must be \"file\" or \"keyring\"", c.Store.Backend)
	}
	if err := validateBareHost("gitlab.host", c.GitLab.Host); err != nil {
		return err
	}
	if err := validateBareHost("gitlab.ssh_host", c.GitLab.SSHHost); err != nil {
		return err
	}
	if err := validateBareHost("github.host", c.GitHub.Host); err != nil {
		return err
	}
	for org, oc := range c.GitHub.Orgs {
		if !orgNameRE.MatchString(org) {
			return fmt.Errorf("invalid github.orgs key %q", org)
		}
		if err := validatePlaceholder("api_placeholder", org, oc.APIPlaceholder); err != nil {
			return err
		}
		if err := validatePlaceholder("git_basic_placeholder", org, oc.GitBasicPlaceholder); err != nil {
			return err
		}
	}
	if c.GitHub.DefaultOrg != "" {
		if _, ok := c.GitHub.Orgs[c.GitHub.DefaultOrg]; !ok {
			return fmt.Errorf("github.default_org %q is not defined in github.orgs", c.GitHub.DefaultOrg)
		}
	}
	if len(c.Agents) == 0 {
		return errors.New("agents map must declare at least one agent")
	}
	for name := range c.Agents {
		a := c.Agents[name]
		if !agentNameRE.MatchString(name) {
			return fmt.Errorf("invalid agent name %q: must match %s", name, agentNameRE.String())
		}
		if strings.TrimSpace(a.Binary) == "" || !filepath.IsAbs(a.Binary) {
			return fmt.Errorf("agent %q: binary must be an absolute path", name)
		}
		if strings.TrimSpace(a.GitName) == "" || strings.TrimSpace(a.GitEmail) == "" {
			return fmt.Errorf("agent %q: git_name and git_email are required", name)
		}
		if a.TokenFile != "" && !filepath.IsAbs(a.TokenFile) {
			return fmt.Errorf("agent %q: token_file must be an absolute path", name)
		}
		if a.SigningKeyFile != "" && !filepath.IsAbs(a.SigningKeyFile) {
			return fmt.Errorf("agent %q: signing_key_file must be an absolute path", name)
		}
		for k := range a.ExtraEnv {
			if !envKeyRE.MatchString(k) {
				return fmt.Errorf("agent %q: invalid extra_env key %q", name, k)
			}
		}
	}
	return nil
}

// IdentityDir returns the per-agent generated config directory.
func (c *Config) IdentityDir(agent string) string {
	return filepath.Join(c.DataDir, "identities", agent)
}

// InternalBinDir returns the directory holding internal shims (such as `gh`)
// prepended to PATH only inside wrapped agent sessions.
func (c *Config) InternalBinDir() string {
	return filepath.Join(c.DataDir, "bin")
}

// TokensDir returns the directory where FileStore stores session tokens by
// default.
func (c *Config) TokensDir() string {
	return filepath.Join(c.StateDir, "tokens")
}

// KeysDir returns the directory where synced SSH commit-signing keys are stored
// by default.
func (c *Config) KeysDir() string {
	return filepath.Join(c.StateDir, "keys")
}

// SessionsMetadataPath returns the path storing non-secret session metadata
// (session IDs, labels, expiry) for `status` and `revoke`.
func (c *Config) SessionsMetadataPath() string {
	return filepath.Join(c.StateDir, "sessions.json")
}

// EffectiveSigningKeyFile returns the signing key path for agent, or "" if
// signing is not configured for that agent.
func (c *Config) EffectiveSigningKeyFile(agentName string) string {
	a, ok := c.Agents[agentName]
	if !ok {
		return ""
	}
	if a.SigningKeyFile != "" {
		return a.SigningKeyFile
	}
	if a.InfisicalPrefix != "" {
		return filepath.Join(c.KeysDir(), agentName+"_signing_ed25519")
	}
	return ""
}

// DisableMCP reports whether --no-mcp-servers should be passed to infisical av run.
func (c *Config) DisableMCP() bool {
	if c.DisableMCPServers == nil {
		return true
	}
	return *c.DisableMCPServers
}

func validateHostPort(addr string) error {
	if strings.Contains(addr, "://") {
		return errors.New("must be host:port without a URL scheme")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || port == "" {
		return fmt.Errorf("must be a host:port pair (got %q)", addr)
	}
	return nil
}

func validateBareHost(field, value string) error {
	if value == "" {
		return nil
	}
	if strings.ContainsAny(value, ":/ \t\r\n") {
		return fmt.Errorf("invalid %s %q: must be a bare hostname", field, value)
	}
	return nil
}

func validatePlaceholder(field, org, value string) error {
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, " \t\r\n'\"\\") {
		return fmt.Errorf("github.orgs.%s.%s must be a non-empty token without whitespace or quotes", org, field)
	}
	return nil
}

func expandHome(p string) string {
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return p
		}
		if p == "~" {
			return home
		}
		return filepath.Join(home, p[2:])
	}
	return p
}
