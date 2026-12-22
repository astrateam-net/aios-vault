package installer_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/installer"
)

func TestInstallAndUninstall(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	fakeSelf := filepath.Join(root, "aios-vault")
	if runtime.GOOS == "windows" {
		fakeSelf += ".exe"
	}
	if err := os.WriteFile(fakeSelf, []byte("fake-binary"), 0o755); err != nil {
		t.Fatalf("write fake self: %v", err)
	}

	cfg := &config.Config{
		Version:      1,
		ProxyAddress: "10.2.130.254:17323",
		WrapperDir:   filepath.Join(root, "wrappers"),
		DataDir:      filepath.Join(root, "data"),
		StateDir:     filepath.Join(root, "state"),
		GitHub: config.GitHubConfig{
			Host:       "github.com",
			DefaultOrg: "astrateam-net",
			Orgs: map[string]config.GitHubOrgConfig{
				"astrateam-net": {
					APIPlaceholder:      "__AV_GH_ASTRATEAM_NET__",
					GitBasicPlaceholder: "__AV_GH_BASIC_ASTRATEAM_NET__",
				},
			},
		},
		Agents: map[string]config.AgentConfig{
			"claude": {
				Binary:   filepath.Join(root, "real", "claude"),
				GitName:  "Claude",
				GitEmail: "claude@ai.astrateam.net",
			},
		},
	}
	cfg.Normalize()

	res, err := installer.Install(cfg, fakeSelf)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	wrapperPath := res.AgentWrappers["claude"]
	if _, err := os.Stat(wrapperPath); err != nil {
		t.Fatalf("wrapper missing at %s: %v", wrapperPath, err)
	}
	if _, err := os.Stat(res.GHWrapper); err != nil {
		t.Fatalf("gh wrapper missing at %s: %v", res.GHWrapper, err)
	}

	if err := installer.Uninstall(cfg); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(wrapperPath); !os.IsNotExist(err) {
		t.Fatalf("expected wrapper removed, got err=%v", err)
	}
}
