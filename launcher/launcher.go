// Package launcher executes wrapped AI agent CLIs through `infisical av run`
// and routes `gh` invocations to the matching GitHub organization placeholder.
package launcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/ghrouter"
	"github.com/astrateam-net/aios-vault/store"
)

const (
	// EnvWrapped is exported inside wrapped agent processes to prevent recursion.
	EnvWrapped = "AIOS_VAULT_WRAPPED"
	// EnvLegacyWrapped is also exported for compatibility with existing checks.
	EnvLegacyWrapped = "ASTRA_AGENT_WRAPPED"
)

// ExitCodeError carries the non-zero exit code of a child process (used on
// platforms without syscall.Exec, such as Windows).
type ExitCodeError struct {
	Code int
}

func (e *ExitCodeError) Error() string {
	return fmt.Sprintf("process exited with status %d", e.Code)
}

// Executor replaces or runs the target process with binary, args, and env.
type Executor interface {
	Exec(ctx context.Context, binary string, args []string, env []string) error
}

// DefaultExecutor returns the platform-native Executor (syscall.Exec on Unix,
// signal-forwarding os/exec on Windows).
func DefaultExecutor() Executor {
	return nativeExecutor{}
}

// Launcher coordinates wrapped execution for agents and internal shims.
type Launcher struct {
	Config   *config.Config
	Tokens   store.TokenStore
	Executor Executor
	Environ  func() []string
}

// New constructs a Launcher with the platform default Executor.
func New(cfg *config.Config, tokens store.TokenStore) *Launcher {
	return &Launcher{
		Config:   cfg,
		Tokens:   tokens,
		Executor: DefaultExecutor(),
		Environ:  os.Environ,
	}
}

// LaunchAgent executes agentName with args wrapped in its Infisical Agent Vault
// session and isolated identities. It never writes to stdout.
func (l *Launcher) LaunchAgent(ctx context.Context, agentName string, args []string) error {
	agent, ok := l.Config.Agents[agentName]
	if !ok {
		return fmt.Errorf("unknown agent %q", agentName)
	}

	baseEnv := l.environ()
	if envGet(baseEnv, EnvWrapped) != "" || envGet(baseEnv, EnvLegacyWrapped) != "" {
		return l.exec().Exec(ctx, agent.Binary, args, baseEnv)
	}
	if isFastPath(args) {
		return l.exec().Exec(ctx, agent.Binary, args, baseEnv)
	}

	token, err := l.Tokens.Get(agentName)
	if err != nil {
		return fmt.Errorf("missing session token for %q (%s): %w", agentName, l.Tokens.Describe(agentName), err)
	}

	env := l.buildAgentEnv(baseEnv, agentName, &agent, token)
	avArgs := l.buildAVArgs(agent.Binary, args)
	return l.exec().Exec(ctx, l.Config.InfisicalBinary, avArgs, env)
}

// LaunchGH executes the real `gh` binary with GH_TOKEN set to the Agent Vault
// placeholder matching the target GitHub organization.
func (l *Launcher) LaunchGH(ctx context.Context, args []string) error {
	baseEnv := l.environ()
	originURL := readGitOrigin(ctx)
	owner := ghrouter.ResolveOwner(args, l.Config.GitHub.Host, originURL)
	token := ghrouter.SelectToken(owner, l.Config.GitHub.Orgs, l.Config.GitHub.DefaultOrg)

	env := baseEnv
	if token != "" {
		env = envSet(env, "GH_TOKEN", token)
	}

	realGH, err := l.resolveGHBinary(baseEnv)
	if err != nil {
		return err
	}
	return l.exec().Exec(ctx, realGH, args, env)
}

func (l *Launcher) buildAgentEnv(base []string, agentName string, agent *config.AgentConfig, token string) []string {
	identDir := l.Config.IdentityDir(agentName)
	gitconfigPath := filepath.Join(identDir, "gitconfig")
	glabDir := filepath.Join(identDir, "glab")
	ghDir := filepath.Join(identDir, "gh")

	env := slices.Clone(base)
	// Strip host SSH/GPG agent sockets so wrapped agents cannot silently use the
	// user's personal SSH agent (e.g. 1Password) instead of their own identity.
	for _, k := range []string{"SSH_AUTH_SOCK", "SSH_AGENT_PID", "GPG_AGENT_INFO"} {
		env = envUnset(env, k)
	}
	env = envSet(env, EnvWrapped, agentName)
	env = envSet(env, EnvLegacyWrapped, agentName)
	env = envSet(env, "GIT_CONFIG_GLOBAL", gitconfigPath)
	env = envSet(env, "GIT_CONFIG_NOSYSTEM", "1")
	env = envSet(env, "GIT_TERMINAL_PROMPT", "0")
	env = envSet(env, "GLAB_CONFIG_DIR", glabDir)
	env = envSet(env, "NODE_USE_ENV_PROXY", "1")
	env = envSet(env, "INFISICAL_DISABLE_UPDATE_CHECK", "true")

	hasGHIdentity := l.Config.GitHub.Host != "" && agent.GitHubGitName != "" && agent.GitHubGitEmail != ""
	if !hasGHIdentity {
		env = envSet(env, "GIT_AUTHOR_NAME", agent.GitName)
		env = envSet(env, "GIT_AUTHOR_EMAIL", agent.GitEmail)
		env = envSet(env, "GIT_COMMITTER_NAME", agent.GitName)
		env = envSet(env, "GIT_COMMITTER_EMAIL", agent.GitEmail)
	}

	if l.Config.GitLab.Host != "" {
		env = envSet(env, "GITLAB_HOST", l.Config.GitLab.Host)
		env = envSet(env, "GITLAB_TOKEN", l.Config.GitLab.TokenPlaceholder)
	}
	if l.Config.GitHub.Host != "" {
		env = envSet(env, "GH_CONFIG_DIR", ghDir)
	}
	if len(l.Config.GitHub.Orgs) > 0 {
		curPath := envGet(env, "PATH")
		internalBin := l.Config.InternalBinDir()
		if curPath == "" {
			env = envSet(env, "PATH", internalBin)
		} else {
			env = envSet(env, "PATH", internalBin+string(os.PathListSeparator)+curPath)
		}
		if l.Config.GitHub.DefaultOrg != "" {
			if oc, ok := l.Config.GitHub.Orgs[l.Config.GitHub.DefaultOrg]; ok {
				env = envSet(env, "GH_TOKEN", oc.APIPlaceholder)
				env = envSet(env, "GITHUB_TOKEN", oc.APIPlaceholder)
			}
		}
	}

	extraKeys := make([]string, 0, len(agent.ExtraEnv))
	for k := range agent.ExtraEnv {
		extraKeys = append(extraKeys, k)
	}
	slices.Sort(extraKeys)
	for _, k := range extraKeys {
		env = envSet(env, k, agent.ExtraEnv[k])
	}

	env = envSet(env, "INFISICAL_AGENT_VAULT_SESSION_TOKEN", token)
	return env
}

func (l *Launcher) buildAVArgs(realBin string, args []string) []string {
	out := make([]string, 0, 14+len(args))
	out = append(out, "av", "run", "--proxy", l.Config.ProxyAddress)
	if l.Config.InfisicalDomain != "" {
		out = append(out, "--domain", l.Config.InfisicalDomain)
	}
	if l.Config.CAFingerprint != "" {
		out = append(out, "--ca-fingerprint", l.Config.CAFingerprint)
	}
	if len(l.Config.NoProxy) > 0 {
		out = append(out, "--no-proxy", strings.Join(l.Config.NoProxy, ","))
	}
	if l.Config.DisableSkills {
		out = append(out, "--no-skills")
	}
	if l.Config.DisableMCP() {
		out = append(out, "--no-mcp-servers")
	}
	out = append(out, "--", realBin)
	out = append(out, args...)
	return out
}

func (l *Launcher) resolveGHBinary(env []string) (string, error) {
	if l.Config.GitHub.Binary != "" {
		return l.Config.GitHub.Binary, nil
	}
	skipDirs := map[string]struct{}{
		filepath.Clean(l.Config.InternalBinDir()): {},
		filepath.Clean(l.Config.WrapperDir):       {},
	}
	exeName := "gh"
	if runtime.GOOS == "windows" {
		exeName = "gh.exe"
	}
	for _, dir := range filepath.SplitList(envGet(env, "PATH")) {
		clean := filepath.Clean(dir)
		if _, skip := skipDirs[clean]; skip {
			continue
		}
		candidate := filepath.Join(clean, exeName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("could not locate real gh binary on PATH; set github.binary in config")
}

func (l *Launcher) exec() Executor {
	if l.Executor != nil {
		return l.Executor
	}
	return DefaultExecutor()
}

func (l *Launcher) environ() []string {
	if l.Environ != nil {
		return l.Environ()
	}
	return os.Environ()
}

func isFastPath(args []string) bool {
	if len(args) != 1 {
		return false
	}
	switch args[0] {
	case "--version", "-v", "-V", "--help", "-h":
		return true
	default:
		return false
	}
}

func readGitOrigin(ctx context.Context) string {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, "git", "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func envGet(env []string, key string) string {
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if sameEnvKey(k, key) {
			return v
		}
	}
	return ""
}

func envSet(env []string, key, value string) []string {
	kv := key + "=" + value
	for i, entry := range env {
		k, _, ok := strings.Cut(entry, "=")
		if ok && sameEnvKey(k, key) {
			env[i] = kv
			return env
		}
	}
	return append(env, kv)
}

func envUnset(env []string, key string) []string {
	out := env[:0]
	for _, entry := range env {
		k, _, ok := strings.Cut(entry, "=")
		if ok && sameEnvKey(k, key) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func sameEnvKey(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
