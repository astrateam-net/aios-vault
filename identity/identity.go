// Package identity generates isolated per-agent Git, GitLab CLI (glab), and
// GitHub CLI (gh) configuration files.
package identity

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v3"

	"github.com/astrateam-net/aios-vault/config"
)

// Generator materializes one tool's isolated identity files inside identDir.
type Generator interface {
	Name() string
	Generate(cfg *config.Config, agentName string, agent *config.AgentConfig, identDir string) error
}

// DefaultGenerators returns the built-in identity generators (git, glab, gh).
func DefaultGenerators() []Generator {
	return []Generator{
		GitGenerator{},
		GitLabGenerator{},
		GitHubGenerator{},
	}
}

// GenerateAll runs generators (or DefaultGenerators when none are passed) for
// every agent defined in cfg.
func GenerateAll(cfg *config.Config, generators ...Generator) error {
	if len(generators) == 0 {
		generators = DefaultGenerators()
	}
	names := make([]string, 0, len(cfg.Agents))
	for name := range cfg.Agents {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		agent := cfg.Agents[name]
		identDir := cfg.IdentityDir(name)
		if err := os.MkdirAll(identDir, 0o700); err != nil {
			return fmt.Errorf("create identity dir %s: %w", identDir, err)
		}
		for _, g := range generators {
			if err := g.Generate(cfg, name, &agent, identDir); err != nil {
				return fmt.Errorf("agent %s (%s): %w", name, g.Name(), err)
			}
		}
	}
	return nil
}

// GitGenerator writes per-agent gitconfig and optional gitconfig-github files.
type GitGenerator struct{}

// Name returns the generator identifier.
func (GitGenerator) Name() string { return "git" }

type gitConfigData struct {
	GitName            string
	GitEmail           string
	SigningKey         string
	AllowedSignersFile string
	GitLabHost         string
	GitLabSSHHosts     []string
	GitHubHost         string
	GitHubOrgs         []gitHubOrgEntry
	GitHubConfigPath   string
	IncludePatterns    []string
}

type gitHubOrgEntry struct {
	Org                 string
	GitBasicPlaceholder string
}

type gitHubIdentityData struct {
	Name    string
	Email   string
	GPGSign string
}

var gitConfigTmpl = template.Must(template.New("gitconfig").Parse(`[user]
	name = {{.GitName}}
	email = {{.GitEmail}}
{{- if .SigningKey}}
	signingkey = {{.SigningKey}}
[gpg]
	format = ssh
{{- if .AllowedSignersFile}}
[gpg "ssh"]
	allowedSignersFile = {{.AllowedSignersFile}}
{{- end}}
[commit]
	gpgsign = true
[tag]
	gpgsign = true
{{- end}}
{{- if .GitLabHost}}
[url "https://{{.GitLabHost}}/"]
{{- range .GitLabSSHHosts}}
	insteadOf = git@{{.}}:
	insteadOf = ssh://git@{{.}}/
{{- end}}
{{- end}}
{{- if .GitHubHost}}
[url "https://{{.GitHubHost}}/"]
	insteadOf = git@{{.GitHubHost}}:
	insteadOf = ssh://git@{{.GitHubHost}}/
{{- range .GitHubOrgs}}
[http "https://{{$.GitHubHost}}/{{.Org}}/"]
	extraHeader = Authorization: Basic {{.GitBasicPlaceholder}}
{{- end}}
{{- end}}
{{- if .GitHubConfigPath}}
{{- range .IncludePatterns}}
[includeIf "{{.}}"]
	path = {{$.GitHubConfigPath}}
{{- end}}
{{- end}}
[credential]
	helper =
`))

var gitHubIdentityTmpl = template.Must(template.New("gitconfig-github").Parse(`[user]
	name = {{.Name}}
	email = {{.Email}}
[commit]
	gpgsign = {{.GPGSign}}
[tag]
	gpgsign = {{.GPGSign}}
`))

// Generate writes gitconfig (and gitconfig-github when GitHub bot identity is
// configured) into identDir.
func (GitGenerator) Generate(cfg *config.Config, agentName string, agent *config.AgentConfig, identDir string) error {
	data := gitConfigData{
		GitName:    agent.GitName,
		GitEmail:   agent.GitEmail,
		GitLabHost: cfg.GitLab.Host,
		GitHubHost: cfg.GitHub.Host,
	}

	if keyFile := cfg.EffectiveSigningKeyFile(agentName); keyFile != "" {
		data.SigningKey = filepath.ToSlash(keyFile)
		if pubBytes, err := os.ReadFile(keyFile + ".pub"); err == nil { //nolint:gosec // configured public key path
			pub := strings.TrimSpace(string(pubBytes))
			if pub != "" {
				signersPath := filepath.Join(identDir, "allowed_signers")
				line := agent.GitEmail + " " + pub + "\n"
				if err := os.WriteFile(signersPath, []byte(line), 0o600); err != nil { //nolint:gosec // path is inside configured identDir
					return fmt.Errorf("write %s: %w", signersPath, err)
				}
				data.AllowedSignersFile = filepath.ToSlash(signersPath)
			}
		}
	}
	if cfg.GitLab.Host != "" {
		data.GitLabSSHHosts = append(data.GitLabSSHHosts, cfg.GitLab.Host)
		if cfg.GitLab.SSHHost != "" && cfg.GitLab.SSHHost != cfg.GitLab.Host {
			data.GitLabSSHHosts = append(data.GitLabSSHHosts, cfg.GitLab.SSHHost)
		}
	}
	if cfg.GitHub.Host != "" {
		orgNames := make([]string, 0, len(cfg.GitHub.Orgs))
		for org := range cfg.GitHub.Orgs {
			orgNames = append(orgNames, org)
		}
		slices.Sort(orgNames)
		data.GitHubOrgs = make([]gitHubOrgEntry, 0, len(orgNames))
		for _, org := range orgNames {
			data.GitHubOrgs = append(data.GitHubOrgs, gitHubOrgEntry{
				Org:                 org,
				GitBasicPlaceholder: cfg.GitHub.Orgs[org].GitBasicPlaceholder,
			})
		}
	}

	if cfg.GitHub.Host != "" && agent.GitHubGitName != "" && agent.GitHubGitEmail != "" {
		ghPath := filepath.Join(identDir, "gitconfig-github")
		gpgSign := "false"
		if agent.GitHubGPGSign {
			gpgSign = "true"
		}
		var ghBuf bytes.Buffer
		if err := gitHubIdentityTmpl.Execute(&ghBuf, gitHubIdentityData{
			Name:    agent.GitHubGitName,
			Email:   agent.GitHubGitEmail,
			GPGSign: gpgSign,
		}); err != nil {
			return fmt.Errorf("render gitconfig-github: %w", err)
		}
		if err := os.WriteFile(ghPath, ghBuf.Bytes(), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", ghPath, err)
		}
		data.GitHubConfigPath = filepath.ToSlash(ghPath)
		data.IncludePatterns = []string{
			"hasconfig:remote.*.url:https://" + cfg.GitHub.Host + "/**",
			"hasconfig:remote.*.url:git@" + cfg.GitHub.Host + ":**",
			"hasconfig:remote.*.url:ssh://git@" + cfg.GitHub.Host + "/**",
		}
	}

	var buf bytes.Buffer
	if err := gitConfigTmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("render gitconfig: %w", err)
	}
	outPath := filepath.Join(identDir, "gitconfig")
	if err := os.WriteFile(outPath, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}
	return nil
}

// GitLabGenerator writes an isolated glab/config.yml forcing HTTPS and
// non-interactive behavior.
type GitLabGenerator struct{}

// Name returns the generator identifier.
func (GitLabGenerator) Name() string { return "glab" }

type glabHostConfig struct {
	APIProtocol string `yaml:"api_protocol"`
	GitProtocol string `yaml:"git_protocol"`
}

type glabConfig struct {
	GitProtocol  string                    `yaml:"git_protocol"`
	CheckUpdate  bool                      `yaml:"check_update"`
	ShowWhatsNew bool                      `yaml:"show_whats_new"`
	NoPrompt     bool                      `yaml:"no_prompt"`
	Telemetry    bool                      `yaml:"telemetry"`
	Host         string                    `yaml:"host"`
	Hosts        map[string]glabHostConfig `yaml:"hosts"`
}

// Generate writes glab/config.yml when cfg.GitLab.Host is set.
func (GitLabGenerator) Generate(cfg *config.Config, _ string, _ *config.AgentConfig, identDir string) error {
	glabDir := filepath.Join(identDir, "glab")
	if err := os.MkdirAll(glabDir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", glabDir, err)
	}
	if cfg.GitLab.Host == "" {
		return nil
	}
	doc := glabConfig{
		GitProtocol:  "https",
		CheckUpdate:  false,
		ShowWhatsNew: false,
		NoPrompt:     true,
		Telemetry:    false,
		Host:         cfg.GitLab.Host,
		Hosts: map[string]glabHostConfig{
			cfg.GitLab.Host: {
				APIProtocol: "https",
				GitProtocol: "https",
			},
		},
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("marshal glab config: %w", err)
	}
	if err := os.WriteFile(filepath.Join(glabDir, "config.yml"), out, 0o600); err != nil {
		return fmt.Errorf("write glab config: %w", err)
	}
	return nil
}

// GitHubGenerator writes an isolated gh/config.yml forcing HTTPS and disabling
// interactive prompts.
type GitHubGenerator struct{}

// Name returns the generator identifier.
func (GitHubGenerator) Name() string { return "gh" }

type ghConfig struct {
	GitProtocol string `yaml:"git_protocol"`
	Prompt      string `yaml:"prompt"`
	Version     string `yaml:"version"`
}

// Generate writes gh/config.yml when cfg.GitHub.Host is set.
func (GitHubGenerator) Generate(cfg *config.Config, _ string, _ *config.AgentConfig, identDir string) error {
	if cfg.GitHub.Host == "" {
		return nil
	}
	ghDir := filepath.Join(identDir, "gh")
	if err := os.MkdirAll(ghDir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", ghDir, err)
	}
	out, err := yaml.Marshal(ghConfig{
		GitProtocol: "https",
		Prompt:      "disabled",
		Version:     "1",
	})
	if err != nil {
		return fmt.Errorf("marshal gh config: %w", err)
	}
	if err := os.WriteFile(filepath.Join(ghDir, "config.yml"), out, 0o600); err != nil {
		return fmt.Errorf("write gh config: %w", err)
	}
	return nil
}
