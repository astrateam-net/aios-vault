// Package ghrouter selects the appropriate Agent Vault GitHub organization
// placeholder token from `gh` CLI arguments or the current git origin remote.
package ghrouter

import (
	"strings"

	giturls "github.com/whilp/git-urls"

	"github.com/astrateam-net/aios-vault/config"
)

var repoSubcommands = map[string]struct{}{
	"clone":     {},
	"view":      {},
	"edit":      {},
	"fork":      {},
	"sync":      {},
	"create":    {},
	"delete":    {},
	"archive":   {},
	"unarchive": {},
	"rename":    {},
	"list":      {},
}

// ExtractOwner parses a repository specifier (owner/repo, host/owner/repo,
// HTTPS URL, or SSH URL) and returns its GitHub owner login when it targets
// ghHost (or has no host).
func ExtractOwner(spec, ghHost string) (string, bool) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", false
	}
	targetHost := strings.ToLower(strings.TrimSpace(ghHost))
	if targetHost == "" {
		targetHost = "github.com"
	}

	// Handle full URLs and SCP-like git@host:owner/repo via whilp/git-urls.
	if strings.Contains(spec, "://") || strings.Contains(spec, ":") {
		u, err := giturls.Parse(spec)
		if err != nil {
			return "", false
		}
		if u.Hostname() != "" && !strings.EqualFold(u.Hostname(), targetHost) {
			return "", false
		}
		return firstPathSegment(u.Path)
	}

	// Bare host/owner/repo or owner/repo form.
	trimmed := strings.TrimPrefix(spec, "/")
	if strings.HasPrefix(strings.ToLower(trimmed), targetHost+"/") {
		trimmed = trimmed[len(targetHost)+1:]
	}
	return firstPathSegment(trimmed)
}

func firstPathSegment(p string) (string, bool) {
	p = strings.TrimPrefix(p, "/")
	owner, rest, ok := strings.Cut(p, "/")
	if !ok || owner == "" || rest == "" {
		return "", false
	}
	return owner, true
}

// ResolveOwner inspects `gh` CLI arguments and falls back to originURL to
// determine the target GitHub organization or user login.
func ResolveOwner(args []string, ghHost, originURL string) string {
	prevIsRepo := false
	for _, arg := range args {
		if prevIsRepo {
			prevIsRepo = false
			if owner, ok := ExtractOwner(arg, ghHost); ok {
				return owner
			}
			continue
		}
		switch {
		case arg == "-R" || arg == "--repo":
			prevIsRepo = true
		case strings.HasPrefix(arg, "-R="):
			if owner, ok := ExtractOwner(strings.TrimPrefix(arg, "-R="), ghHost); ok {
				return owner
			}
		case strings.HasPrefix(arg, "--repo="):
			if owner, ok := ExtractOwner(strings.TrimPrefix(arg, "--repo="), ghHost); ok {
				return owner
			}
		case strings.HasPrefix(arg, "https://") || strings.HasPrefix(arg, "http://"):
			if owner, ok := ExtractOwner(arg, ghHost); ok {
				return owner
			}
		}
	}

	if len(args) >= 2 && args[0] == "api" {
		for _, arg := range args[1:] {
			if strings.HasPrefix(arg, "-") {
				continue
			}
			clean := strings.TrimPrefix(arg, "/")
			for _, prefix := range []string{"repos/", "orgs/", "users/"} {
				if rest, ok := strings.CutPrefix(clean, prefix); ok {
					owner, _, _ := strings.Cut(rest, "/")
					if owner != "" {
						return owner
					}
				}
			}
			break
		}
	}

	if len(args) >= 3 && args[0] == "repo" {
		if _, ok := repoSubcommands[args[1]]; ok {
			for _, arg := range args[2:] {
				if strings.HasPrefix(arg, "-") {
					continue
				}
				if owner, ok := ExtractOwner(arg, ghHost); ok {
					return owner
				}
				if args[1] == "list" && arg != "" && !strings.Contains(arg, "/") {
					return arg
				}
				break
			}
		}
	}

	if originURL != "" {
		if owner, ok := ExtractOwner(originURL, ghHost); ok {
			return owner
		}
	}
	return ""
}

// SelectToken matches owner (case-insensitively) against orgs and falls back to
// defaultOrg's APIPlaceholder when no explicit match exists.
func SelectToken(owner string, orgs map[string]config.GitHubOrgConfig, defaultOrg string) string {
	if owner != "" {
		for org, oc := range orgs {
			if strings.EqualFold(org, owner) {
				return oc.APIPlaceholder
			}
		}
	}
	if defaultOrg != "" {
		if oc, ok := orgs[defaultOrg]; ok {
			return oc.APIPlaceholder
		}
	}
	return ""
}
