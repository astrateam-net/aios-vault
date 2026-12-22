package identity_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/identity"
)

func TestGenerateAll(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	cfg := &config.Config{
		Version:      1,
		ProxyAddress: "10.2.130.254:17323",
		DataDir:      filepath.Join(root, "data"),
		StateDir:     filepath.Join(root, "state"),
		GitLab: config.GitLabConfig{
			Host:    "code.astrateam.net",
			SSHHost: "git.astrateam.net",
		},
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
				Binary:          filepath.Join(root, "real", "claude"),
				InfisicalPrefix: "CLAUDE",
				GitName:         "Claude",
				GitEmail:        "claude@ai.astrateam.net",
				GitHubGitName:   "svc-claude-ai[bot]",
				GitHubGitEmail:  "370503587+svc-claude-ai[bot]@users.noreply.github.com",
			},
		},
	}
	cfg.Normalize()

	if err := identity.GenerateAll(cfg); err != nil {
		t.Fatalf("GenerateAll: %v", err)
	}

	identDir := cfg.IdentityDir("claude")
	gcBytes, err := os.ReadFile(filepath.Join(identDir, "gitconfig"))
	if err != nil {
		t.Fatalf("read gitconfig: %v", err)
	}
	gc := string(gcBytes)
	for _, want := range []string{
		"name = Claude",
		"email = claude@ai.astrateam.net",
		"format = ssh",
		"gpgsign = true",
		`[url "https://code.astrateam.net/"]`,
		"insteadOf = git@git.astrateam.net:",
		`[http "https://github.com/astrateam-net/"]`,
		"extraHeader = Authorization: Basic __AV_GH_BASIC_ASTRATEAM_NET__",
		`[includeIf "hasconfig:remote.*.url:https://github.com/**"]`,
		"helper =",
	} {
		if !strings.Contains(gc, want) {
			t.Errorf("gitconfig missing %q:\n%s", want, gc)
		}
	}

	ghGCBytes, err := os.ReadFile(filepath.Join(identDir, "gitconfig-github"))
	if err != nil {
		t.Fatalf("read gitconfig-github: %v", err)
	}
	if !strings.Contains(string(ghGCBytes), "svc-claude-ai[bot]") || !strings.Contains(string(ghGCBytes), "gpgsign = false") {
		t.Fatalf("unexpected gitconfig-github:\n%s", string(ghGCBytes))
	}

	glabBytes, err := os.ReadFile(filepath.Join(identDir, "glab", "config.yml"))
	if err != nil || !strings.Contains(string(glabBytes), "code.astrateam.net") {
		t.Fatalf("unexpected glab config: %q (%v)", string(glabBytes), err)
	}
	ghCfgBytes, err := os.ReadFile(filepath.Join(identDir, "gh", "config.yml"))
	if err != nil || !strings.Contains(string(ghCfgBytes), "git_protocol: https") {
		t.Fatalf("unexpected gh config: %q (%v)", string(ghCfgBytes), err)
	}
}
