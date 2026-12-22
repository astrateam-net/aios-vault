// Package installer materializes per-agent identities and installs cross-platform
// multicall shims pointing at the aios-vault executable.
package installer

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/identity"
)

// Result summarizes the wrappers installed by Install.
type Result struct {
	AgentWrappers map[string]string
	GHWrapper     string
}

// Install generates all per-agent identity files and installs multicall
// wrappers pointing to selfPath (resolved through symlinks).
func Install(cfg *config.Config, selfPath string) (*Result, error) {
	resolvedSelf, err := resolveSelf(selfPath)
	if err != nil {
		return nil, err
	}

	if err := identity.GenerateAll(cfg); err != nil {
		return nil, fmt.Errorf("generate identities: %w", err)
	}

	if err := os.MkdirAll(cfg.WrapperDir, 0o750); err != nil {
		return nil, fmt.Errorf("create wrapper_dir %s: %w", cfg.WrapperDir, err)
	}

	res := &Result{
		AgentWrappers: make(map[string]string, len(cfg.Agents)),
	}

	names := make([]string, 0, len(cfg.Agents))
	for name := range cfg.Agents {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		agent := cfg.Agents[name]
		dst := filepath.Join(cfg.WrapperDir, shimFileName(name))
		if samePath(dst, agent.Binary) {
			return nil, fmt.Errorf("agent %q: wrapper path %s must not equal real binary %s", name, dst, agent.Binary)
		}
		if err := installShim(resolvedSelf, dst); err != nil {
			return nil, fmt.Errorf("install wrapper %s: %w", dst, err)
		}
		res.AgentWrappers[name] = dst
	}

	if len(cfg.GitHub.Orgs) > 0 {
		binDir := cfg.InternalBinDir()
		if err := os.MkdirAll(binDir, 0o750); err != nil {
			return nil, fmt.Errorf("create internal bin dir %s: %w", binDir, err)
		}
		ghDst := filepath.Join(binDir, shimFileName("gh"))
		if err := installShim(resolvedSelf, ghDst); err != nil {
			return nil, fmt.Errorf("install gh wrapper %s: %w", ghDst, err)
		}
		res.GHWrapper = ghDst
	}

	return res, nil
}

// Uninstall removes the wrappers created for cfg without deleting real binaries.
func Uninstall(cfg *config.Config) error {
	for name := range cfg.Agents {
		agent := cfg.Agents[name]
		dst := filepath.Join(cfg.WrapperDir, shimFileName(name))
		if samePath(dst, agent.Binary) {
			continue
		}
		if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove wrapper %s: %w", dst, err)
		}
	}
	ghDst := filepath.Join(cfg.InternalBinDir(), shimFileName("gh"))
	if err := os.Remove(ghDst); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove gh wrapper %s: %w", ghDst, err)
	}
	return nil
}

func resolveSelf(selfPath string) (string, error) {
	if selfPath == "" {
		var err error
		selfPath, err = os.Executable()
		if err != nil {
			return "", fmt.Errorf("locate executable: %w", err)
		}
	}
	resolved, err := filepath.EvalSymlinks(selfPath)
	if err != nil {
		return "", fmt.Errorf("resolve executable symlinks for %s: %w", selfPath, err)
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("absolute path for %s: %w", resolved, err)
	}
	return abs, nil
}

func shimFileName(name string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		return name + ".exe"
	}
	return name
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}
