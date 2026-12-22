package config_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/astrateam-net/aios-vault/config"
)

func TestParseAndNormalize(t *testing.T) {
	t.Parallel()

	raw := `
proxy_address: "10.2.130.254:17323"
infisical_domain: "https://vlt.astrateam.net"
ca_fingerprint: "SHA256:8B:A6:48:C3:16:6E:67:44:82:2F:88:B9:F8:2C:BF:7C:09:AB:30:7B:6B:3B:33:59:0A:CD:AA:5C:AC:E3:12:10"
gitlab:
  host: code.astrateam.net
  ssh_host: git.astrateam.net
github:
  default_org: astrateam-net
  orgs:
    astrateam-net:
      api_placeholder: __AV_GH_ASTRATEAM_NET__
      git_basic_placeholder: __AV_GH_BASIC_ASTRATEAM_NET__
agents:
  claude:
    binary: /opt/homebrew/bin/claude
    infisical_prefix: CLAUDE
    git_name: Claude
    git_email: claude@ai.astrateam.net
`
	cfg, err := config.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if cfg.Version != config.CurrentVersion {
		t.Fatalf("expected version %d, got %d", config.CurrentVersion, cfg.Version)
	}
	if cfg.GitHub.Host != "github.com" {
		t.Fatalf("expected default github host github.com, got %q", cfg.GitHub.Host)
	}
	if !cfg.DisableMCP() {
		t.Fatalf("expected DisableMCP default true")
	}
	claude := cfg.Agents["claude"]
	if claude.Bundle != "claude" {
		t.Fatalf("expected default bundle claude, got %q", claude.Bundle)
	}
	keyPath := cfg.EffectiveSigningKeyFile("claude")
	if !strings.HasSuffix(keyPath, filepath.Join("keys", "claude_signing_ed25519")) {
		t.Fatalf("unexpected signing key path: %q", keyPath)
	}
}

func TestValidateRejectsInvalidConfigs(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "proxy with scheme",
			yaml: "proxy_address: http://10.0.0.1:17323\nagents:\n  claude:\n    binary: /usr/bin/claude\n    git_name: C\n    git_email: c@example.com\n",
			want: "proxy_address",
		},
		{
			name: "relative binary",
			yaml: "proxy_address: 10.0.0.1:17323\nagents:\n  claude:\n    binary: claude\n    git_name: C\n    git_email: c@example.com\n",
			want: "absolute path",
		},
		{
			name: "unknown default org",
			yaml: "proxy_address: 10.0.0.1:17323\ngithub:\n  default_org: missing\nagents:\n  claude:\n    binary: /usr/bin/claude\n    git_name: C\n    git_email: c@example.com\n",
			want: "default_org",
		},
		{
			name: "invalid store backend",
			yaml: "proxy_address: 10.0.0.1:17323\nstore:\n  backend: redis\nagents:\n  claude:\n    binary: /usr/bin/claude\n    git_name: C\n    git_email: c@example.com\n",
			want: "store.backend",
		},
		{
			name: "empty agents",
			yaml: "proxy_address: 10.0.0.1:17323\nagents: {}\n",
			want: "at least one agent",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := config.Parse([]byte(tc.yaml))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}
