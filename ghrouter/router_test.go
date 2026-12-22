package ghrouter_test

import (
	"testing"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/ghrouter"
)

func TestResolveOwnerAndSelectToken(t *testing.T) {
	t.Parallel()

	orgs := map[string]config.GitHubOrgConfig{
		"astrateam-net": {APIPlaceholder: "__AV_GH_ASTRATEAM__"},
		"homelab-am":    {APIPlaceholder: "__AV_GH_HOMELAB__"},
		"mrkhachaturov": {APIPlaceholder: "__AV_GH_MRK__"},
	}

	cases := []struct {
		name      string
		args      []string
		originURL string
		wantOwner string
		wantToken string
	}{
		{
			name:      "short -R flag",
			args:      []string{"pr", "list", "-R", "homelab-am/homelab-control-plane"},
			wantOwner: "homelab-am",
			wantToken: "__AV_GH_HOMELAB__",
		},
		{
			name:      "long --repo= with host",
			args:      []string{"issue", "view", "1", "--repo=github.com/mrkhachaturov/crd2schema"},
			wantOwner: "mrkhachaturov",
			wantToken: "__AV_GH_MRK__",
		},
		{
			name:      "full https URL in args",
			args:      []string{"pr", "view", "https://github.com/homelab-am/infra/pull/42"},
			wantOwner: "homelab-am",
			wantToken: "__AV_GH_HOMELAB__",
		},
		{
			name:      "gh api repos path",
			args:      []string{"api", "/repos/mrkhachaturov/crd2schema/pulls"},
			wantOwner: "mrkhachaturov",
			wantToken: "__AV_GH_MRK__",
		},
		{
			name:      "gh repo list bare owner",
			args:      []string{"repo", "list", "homelab-am"},
			wantOwner: "homelab-am",
			wantToken: "__AV_GH_HOMELAB__",
		},
		{
			name:      "fallback to git SSH origin",
			args:      []string{"pr", "status"},
			originURL: "git@github.com:Homelab-AM/cluster.git",
			wantOwner: "Homelab-AM",
			wantToken: "__AV_GH_HOMELAB__",
		},
		{
			name:      "non-github origin falls back to default org",
			args:      []string{"api", "rate_limit"},
			originURL: "git@git.astrateam.net:astrateam/infra/aios.git",
			wantOwner: "",
			wantToken: "__AV_GH_ASTRATEAM__",
		},
		{
			name:      "unknown public github repo falls back to default org",
			args:      []string{"repo", "view", "jdx/mise"},
			wantOwner: "jdx",
			wantToken: "__AV_GH_ASTRATEAM__",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotOwner := ghrouter.ResolveOwner(tc.args, "github.com", tc.originURL)
			if gotOwner != tc.wantOwner {
				t.Fatalf("ResolveOwner = %q, want %q", gotOwner, tc.wantOwner)
			}
			gotToken := ghrouter.SelectToken(gotOwner, orgs, "astrateam-net")
			if gotToken != tc.wantToken {
				t.Fatalf("SelectToken = %q, want %q", gotToken, tc.wantToken)
			}
		})
	}
}
