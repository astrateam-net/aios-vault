package launcher_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/launcher"
	"github.com/astrateam-net/aios-vault/store"
)

type fakeExecutor struct {
	binary string
	args   []string
	env    []string
}

func (f *fakeExecutor) Exec(_ context.Context, binary string, args, env []string) error {
	f.binary = binary
	f.args = slices.Clone(args)
	f.env = slices.Clone(env)
	return nil
}

func newTestConfig(t *testing.T) (*config.Config, *store.FileStore) {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{
		Version:         1,
		ProxyAddress:    "10.2.130.254:17323",
		InfisicalDomain: "https://vlt.astrateam.net",
		CAFingerprint:   "SHA256:8B:A6:48:C3:16:6E:67:44:82:2F:88:B9:F8:2C:BF:7C:09:AB:30:7B:6B:3B:33:59:0A:CD:AA:5C:AC:E3:12:10",
		InfisicalBinary: "/opt/homebrew/bin/infisical",
		WrapperDir:      filepath.Join(root, "wrappers"),
		DataDir:         filepath.Join(root, "data"),
		StateDir:        filepath.Join(root, "state"),
		GitLab: config.GitLabConfig{
			Host:    "code.astrateam.net",
			SSHHost: "git.astrateam.net",
		},
		GitHub: config.GitHubConfig{
			Host:       "github.com",
			Binary:     "/opt/homebrew/bin/gh",
			DefaultOrg: "astrateam-net",
			Orgs: map[string]config.GitHubOrgConfig{
				"astrateam-net": {
					APIPlaceholder:      "__AV_GH_ASTRATEAM_NET__",
					GitBasicPlaceholder: "__AV_GH_BASIC_ASTRATEAM_NET__",
				},
				"homelab-am": {
					APIPlaceholder:      "__AV_GH_HOMELAB_AM__",
					GitBasicPlaceholder: "__AV_GH_BASIC_HOMELAB_AM__",
				},
			},
		},
		Agents: map[string]config.AgentConfig{
			"claude": {
				Binary:         "/opt/homebrew/bin/claude",
				GitName:        "Claude",
				GitEmail:       "claude@ai.astrateam.net",
				GitHubGitName:  "svc-claude-ai[bot]",
				GitHubGitEmail: "370503587+svc-claude-ai[bot]@users.noreply.github.com",
				ExtraEnv: map[string]string{
					"AI_AGENT": "1",
				},
			},
		},
	}
	cfg.Normalize()
	return cfg, store.NewFileStore(cfg.TokensDir(), nil)
}

func TestLaunchAgentWrapsThroughInfisical(t *testing.T) {
	t.Parallel()

	cfg, tokens := newTestConfig(t)
	if err := tokens.Set("claude", "agv_secret_token_123"); err != nil {
		t.Fatalf("Set token: %v", err)
	}

	exec := &fakeExecutor{}
	l := &launcher.Launcher{
		Config:   cfg,
		Tokens:   tokens,
		Executor: exec,
		Environ: func() []string {
			return []string{"PATH=/usr/bin", "SSH_AUTH_SOCK=/tmp/1password.sock", "GPG_AGENT_INFO=/tmp/gpg"}
		},
	}

	if err := l.LaunchAgent(context.Background(), "claude", []string{"--model", "opus"}); err != nil {
		t.Fatalf("LaunchAgent: %v", err)
	}

	if exec.binary != "/opt/homebrew/bin/infisical" {
		t.Fatalf("expected infisical binary, got %q", exec.binary)
	}
	wantArgs := []string{
		"av", "run",
		"--proxy", "10.2.130.254:17323",
		"--domain", "https://vlt.astrateam.net",
		"--ca-fingerprint", cfg.CAFingerprint,
		"--no-mcp-servers",
		"--", "/opt/homebrew/bin/claude", "--model", "opus",
	}
	if !slices.Equal(exec.args, wantArgs) {
		t.Fatalf("args = %v\nwant   %v", exec.args, wantArgs)
	}
	// Ensure token is NEVER passed on argv, only in env.
	for _, a := range exec.args {
		if strings.Contains(a, "agv_secret_token_123") {
			t.Fatalf("session token leaked onto argv: %v", exec.args)
		}
	}

	envMap := parseEnv(exec.env)
	if _, leaked := envMap["SSH_AUTH_SOCK"]; leaked {
		t.Fatalf("SSH_AUTH_SOCK must be scrubbed inside wrapped agent")
	}
	if _, leaked := envMap["GPG_AGENT_INFO"]; leaked {
		t.Fatalf("GPG_AGENT_INFO must be scrubbed inside wrapped agent")
	}
	if envMap["INFISICAL_AGENT_VAULT_SESSION_TOKEN"] != "agv_secret_token_123" {
		t.Fatalf("missing session token in env")
	}
	if envMap["AI_AGENT"] != "1" || envMap["GITLAB_TOKEN"] != "agent-vault-placeholder" {
		t.Fatalf("missing expected env vars: %v", envMap)
	}
	if envMap["GH_TOKEN"] != "__AV_GH_ASTRATEAM_NET__" {
		t.Fatalf("unexpected GH_TOKEN: %q", envMap["GH_TOKEN"])
	}
	if !strings.HasPrefix(envMap["PATH"], cfg.InternalBinDir()) {
		t.Fatalf("expected internal bin dir prepended to PATH, got %q", envMap["PATH"])
	}
	if _, hasAuthor := envMap["GIT_AUTHOR_NAME"]; hasAuthor {
		t.Fatalf("GIT_AUTHOR_NAME must not override includeIf when GitHub bot identity is configured")
	}
}

func TestLaunchAgentFastPathAndFailClosed(t *testing.T) {
	t.Parallel()

	cfg, tokens := newTestConfig(t)
	exec := &fakeExecutor{}
	l := &launcher.Launcher{
		Config:   cfg,
		Tokens:   tokens,
		Executor: exec,
		Environ:  func() []string { return []string{"PATH=/usr/bin"} },
	}

	// Fast-path works even without a token.
	if err := l.LaunchAgent(context.Background(), "claude", []string{"--version"}); err != nil {
		t.Fatalf("fast-path failed: %v", err)
	}
	if exec.binary != "/opt/homebrew/bin/claude" {
		t.Fatalf("fast-path should exec real binary, got %q", exec.binary)
	}

	// Normal invocation must fail closed without a token.
	err := l.LaunchAgent(context.Background(), "claude", []string{"chat"})
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound fail-closed, got %v", err)
	}
}

func TestLaunchGHSelectsOrgToken(t *testing.T) {
	t.Parallel()

	cfg, tokens := newTestConfig(t)
	exec := &fakeExecutor{}
	l := &launcher.Launcher{
		Config:   cfg,
		Tokens:   tokens,
		Executor: exec,
		Environ:  func() []string { return []string{"PATH=/usr/bin"} },
	}

	if err := l.LaunchGH(context.Background(), []string{"pr", "list", "-R", "homelab-am/homelab-control-plane"}); err != nil {
		t.Fatalf("LaunchGH: %v", err)
	}
	if exec.binary != "/opt/homebrew/bin/gh" {
		t.Fatalf("expected real gh binary, got %q", exec.binary)
	}
	if got := parseEnv(exec.env)["GH_TOKEN"]; got != "__AV_GH_HOMELAB_AM__" {
		t.Fatalf("GH_TOKEN = %q, want __AV_GH_HOMELAB_AM__", got)
	}
}

func parseEnv(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok {
			m[k] = v
		}
	}
	return m
}
