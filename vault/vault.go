// Package vault manages Infisical Agent Vault sessions (with onBehalfOf
// delegation) and Ed25519 commit-signing key synchronization.
package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/store"
)

// Credentials holds Infisical Universal Auth credentials for the machine
// identity that mints delegated sessions.
type Credentials struct {
	ClientID     string
	ClientSecret string
}

// SessionRequest describes a new Agent Vault session to create.
type SessionRequest struct {
	ProjectID    string
	AccessBundle string
	OnBehalfOf   string
	TTL          string
	Label        string
}

// Session represents a newly created Agent Vault session.
type Session struct {
	ID        string
	Label     string
	Token     string
	ExpiresAt *time.Time
	CreatedAt time.Time
}

// SessionRecord stores non-secret metadata about an active local session so
// `status` and `revoke` can inspect or revoke it without keeping the token in
// metadata files.
type SessionRecord struct {
	ID         string     `json:"id"`
	Agent      string     `json:"agent"`
	Bundle     string     `json:"bundle"`
	OnBehalfOf string     `json:"on_behalf_of,omitempty"`
	Label      string     `json:"label,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

// Backend abstracts Infisical Agent Vault and Secret Manager operations so the
// sync workflow is testable and extensible.
type Backend interface {
	CreateSession(ctx context.Context, req *SessionRequest) (*Session, error)
	RevokeSession(ctx context.Context, sessionID string) error
	ListSecrets(ctx context.Context, projectID, environment, secretPath string) (map[string]string, error)
}

// SyncResult reports what Sync created or refreshed for one agent.
type SyncResult struct {
	Agent         string
	SessionID     string
	RevokedPrevID string
	ExpiresAt     *time.Time
	SigningKey    string
}

// Sync mints fresh Agent Vault sessions for selectedAgents (or all configured
// agents when empty), revokes previous recorded sessions, stores the new tokens
// in tokens, and fetches Ed25519 signing keys when configured.
func Sync(
	ctx context.Context,
	cfg *config.Config,
	tokens store.TokenStore,
	backend Backend,
	selectedAgents []string,
) ([]SyncResult, error) {
	if strings.TrimSpace(cfg.Sync.ProjectID) == "" {
		return nil, errors.New("sync.project_id is required")
	}

	targetAgents, err := resolveTargetAgents(cfg, selectedAgents)
	if err != nil {
		return nil, err
	}

	records, err := LoadMetadata(cfg.SessionsMetadataPath())
	if err != nil {
		return nil, err
	}

	var signingSecrets map[string]string
	if cfg.Sync.SigningKeys.ProjectID != "" && needsSigningKeys(cfg, targetAgents) {
		signingSecrets, err = backend.ListSecrets(
			ctx,
			cfg.Sync.SigningKeys.ProjectID,
			cfg.Sync.SigningKeys.Environment,
			cfg.Sync.SigningKeys.SecretPath,
		)
		if err != nil {
			return nil, fmt.Errorf("fetch signing keys: %w", err)
		}
	}

	prefix := cfg.Sync.LabelPrefix
	if prefix == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "local"
		}
		prefix = "aios-vault:" + strings.ToLower(host)
	}

	results := make([]SyncResult, 0, len(targetAgents))
	for _, name := range targetAgents {
		agent := cfg.Agents[name]
		var prevID string
		if prev, ok := records[name]; ok && prev.ID != "" {
			if err := backend.RevokeSession(ctx, prev.ID); err != nil {
				return results, fmt.Errorf("revoke previous session %s for %s: %w", prev.ID, name, err)
			}
			prevID = prev.ID
		}

		label := prefix + ":" + name
		sess, err := backend.CreateSession(ctx, &SessionRequest{
			ProjectID:    cfg.Sync.ProjectID,
			AccessBundle: agent.Bundle,
			OnBehalfOf:   agent.OnBehalfOf,
			TTL:          cfg.Sync.SessionTTL,
			Label:        label,
		})
		if err != nil {
			return results, fmt.Errorf("create session for %s: %w", name, err)
		}

		if err := tokens.Set(name, sess.Token); err != nil {
			_ = backend.RevokeSession(ctx, sess.ID)
			return results, fmt.Errorf("store token for %s: %w", name, err)
		}

		records[name] = SessionRecord{
			ID:         sess.ID,
			Agent:      name,
			Bundle:     agent.Bundle,
			OnBehalfOf: agent.OnBehalfOf,
			Label:      label,
			CreatedAt:  sess.CreatedAt,
			ExpiresAt:  sess.ExpiresAt,
		}
		if err := SaveMetadata(cfg.SessionsMetadataPath(), records); err != nil {
			return results, fmt.Errorf("save session metadata: %w", err)
		}

		res := SyncResult{
			Agent:         name,
			SessionID:     sess.ID,
			RevokedPrevID: prevID,
			ExpiresAt:     sess.ExpiresAt,
		}

		if signingSecrets != nil && agent.InfisicalPrefix != "" {
			privKey := signingSecrets[agent.InfisicalPrefix+"_SIGNING_PRIVATE_KEY"]
			pubKey := signingSecrets[agent.InfisicalPrefix+"_SIGNING_PUBLIC_KEY"]
			if privKey == "" {
				return results, fmt.Errorf("missing secret %s_SIGNING_PRIVATE_KEY", agent.InfisicalPrefix)
			}
			privPath := cfg.EffectiveSigningKeyFile(name)
			if err := store.WriteKeyPair(privPath, privPath+".pub", []byte(privKey), []byte(pubKey)); err != nil {
				return results, fmt.Errorf("write signing key for %s: %w", name, err)
			}
			res.SigningKey = privPath
		}

		results = append(results, res)
	}

	return results, nil
}

// Revoke revokes recorded Agent Vault sessions for selectedAgents (or all
// recorded agents when empty) and removes their locally stored tokens.
func Revoke(
	ctx context.Context,
	cfg *config.Config,
	tokens store.TokenStore,
	backend Backend,
	selectedAgents []string,
) ([]string, error) {
	records, err := LoadMetadata(cfg.SessionsMetadataPath())
	if err != nil {
		return nil, err
	}

	var targets []string
	if len(selectedAgents) > 0 {
		targets = slices.Clone(selectedAgents)
	} else {
		targets = make([]string, 0, len(records))
		for name := range records {
			targets = append(targets, name)
		}
		slices.Sort(targets)
	}

	revoked := make([]string, 0, len(targets))
	for _, name := range targets {
		if rec, ok := records[name]; ok && rec.ID != "" {
			if err := backend.RevokeSession(ctx, rec.ID); err != nil {
				return revoked, fmt.Errorf("revoke session %s for %s: %w", rec.ID, name, err)
			}
			delete(records, name)
			revoked = append(revoked, name)
		}
		if err := tokens.Delete(name); err != nil {
			return revoked, fmt.Errorf("delete local token for %s: %w", name, err)
		}
	}

	if err := SaveMetadata(cfg.SessionsMetadataPath(), records); err != nil {
		return revoked, fmt.Errorf("save session metadata: %w", err)
	}
	return revoked, nil
}

// ResolveCredentials reads Universal Auth credentials from environment
// variables, credential files, or an already-authenticated `infisical` CLI
// session (in that order).
func ResolveCredentials(ctx context.Context, cfg *config.Config) (Credentials, error) {
	auth := cfg.Sync.Auth
	if id, sec := strings.TrimSpace(os.Getenv(auth.ClientIDEnv)), strings.TrimSpace(os.Getenv(auth.ClientSecretEnv)); id != "" && sec != "" {
		return Credentials{ClientID: id, ClientSecret: sec}, nil
	}

	if auth.ClientIDFile != "" && auth.ClientSecretFile != "" {
		idBytes, err := os.ReadFile(auth.ClientIDFile) //nolint:gosec // configured credential file
		if err != nil {
			return Credentials{}, fmt.Errorf("read client_id_file: %w", err)
		}
		secBytes, err := os.ReadFile(auth.ClientSecretFile) //nolint:gosec // configured credential file
		if err != nil {
			return Credentials{}, fmt.Errorf("read client_secret_file: %w", err)
		}
		id, sec := strings.TrimSpace(string(idBytes)), strings.TrimSpace(string(secBytes))
		if id != "" && sec != "" {
			return Credentials{ClientID: id, ClientSecret: sec}, nil
		}
	}

	if auth.FromCLI != nil {
		id, err := readSecretViaCLI(ctx, cfg, auth.FromCLI, auth.FromCLI.ClientIDKey)
		if err != nil {
			return Credentials{}, fmt.Errorf("fetch %s via infisical CLI: %w", auth.FromCLI.ClientIDKey, err)
		}
		sec, err := readSecretViaCLI(ctx, cfg, auth.FromCLI, auth.FromCLI.ClientSecretKey)
		if err != nil {
			return Credentials{}, fmt.Errorf("fetch %s via infisical CLI: %w", auth.FromCLI.ClientSecretKey, err)
		}
		return Credentials{ClientID: id, ClientSecret: sec}, nil
	}

	return Credentials{}, fmt.Errorf(
		"no Universal Auth credentials found: set %s/%s, sync.auth.client_*_file, or sync.auth.from_cli",
		auth.ClientIDEnv,
		auth.ClientSecretEnv,
	)
}

func readSecretViaCLI(ctx context.Context, cfg *config.Config, src *config.CLISecretSourceCfg, key string) (string, error) {
	args := []string{
		"secrets", "get", key,
		"--projectId", src.ProjectID,
		"--env", src.Environment,
		"--path", src.SecretPath,
		"--plain",
		"--silent",
	}
	if cfg.InfisicalDomain != "" {
		args = append(args, "--domain", cfg.InfisicalDomain)
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, cfg.InfisicalBinary, args...) //nolint:gosec // configured infisical binary
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("infisical secrets get %s: %w", key, err)
	}
	val := strings.TrimSpace(string(out))
	if val == "" {
		return "", fmt.Errorf("secret %s is empty", key)
	}
	return val, nil
}

// LoadMetadata reads the local session metadata index (returns an empty map if
// the file does not exist yet).
func LoadMetadata(path string) (map[string]SessionRecord, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // configured state file
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return make(map[string]SessionRecord), nil
		}
		return nil, fmt.Errorf("read session metadata %s: %w", path, err)
	}
	var records map[string]SessionRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, fmt.Errorf("parse session metadata %s: %w", path, err)
	}
	if records == nil {
		records = make(map[string]SessionRecord)
	}
	return records, nil
}

// SaveMetadata atomically writes session metadata with mode 0600.
func SaveMetadata(path string, records map[string]SessionRecord) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state dir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal session metadata: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".sessions-*.json")
	if err != nil {
		return fmt.Errorf("create temp metadata file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp metadata file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp metadata file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp metadata file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace metadata file %s: %w", path, err)
	}
	cleanup = false
	return nil
}

func resolveTargetAgents(cfg *config.Config, selected []string) ([]string, error) {
	if len(selected) == 0 {
		out := make([]string, 0, len(cfg.Agents))
		for name := range cfg.Agents {
			out = append(out, name)
		}
		slices.Sort(out)
		return out, nil
	}
	out := make([]string, 0, len(selected))
	for _, name := range selected {
		if _, ok := cfg.Agents[name]; !ok {
			return nil, fmt.Errorf("unknown agent %q", name)
		}
		out = append(out, name)
	}
	return out, nil
}

func needsSigningKeys(cfg *config.Config, agents []string) bool {
	for _, name := range agents {
		if cfg.Agents[name].InfisicalPrefix != "" {
			return true
		}
	}
	return false
}
