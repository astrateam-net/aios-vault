package vault_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/store"
	"github.com/astrateam-net/aios-vault/vault"
)

type fakeBackend struct {
	created []vault.SessionRequest
	revoked []string
	secrets map[string]string
	seq     int
}

func (f *fakeBackend) CreateSession(_ context.Context, req *vault.SessionRequest) (*vault.Session, error) {
	f.seq++
	f.created = append(f.created, *req)
	exp := time.Now().Add(720 * time.Hour).UTC()
	return &vault.Session{
		ID:        req.AccessBundle + "-sess-" + string(rune('0'+f.seq)),
		Label:     req.Label,
		Token:     "agv_tok_" + req.AccessBundle,
		CreatedAt: time.Now().UTC(),
		ExpiresAt: &exp,
	}, nil
}

func (f *fakeBackend) RevokeSession(_ context.Context, sessionID string) error {
	f.revoked = append(f.revoked, sessionID)
	return nil
}

func (f *fakeBackend) ListSecrets(_ context.Context, _, _, _ string) (map[string]string, error) {
	return f.secrets, nil
}

func TestSyncRotateAndRevoke(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	cfg := &config.Config{
		Version:         1,
		ProxyAddress:    "10.2.130.254:17323",
		InfisicalDomain: "https://vlt.astrateam.net",
		DataDir:         filepath.Join(root, "data"),
		StateDir:        filepath.Join(root, "state"),
		Sync: config.SyncConfig{
			ProjectID:   "proj-astracore",
			SessionTTL:  "720h",
			LabelPrefix: "mac:test",
			SigningKeys: config.SigningKeysConfig{
				ProjectID:   "proj-cp",
				Environment: "prod",
				SecretPath:  "/gitlab/signing-keys",
			},
		},
		Agents: map[string]config.AgentConfig{
			"claude": {
				Binary:          "/opt/homebrew/bin/claude",
				Bundle:          "claude",
				OnBehalfOf:      "claude@ai.astrateam.net",
				InfisicalPrefix: "CLAUDE",
				GitName:         "Claude",
				GitEmail:        "claude@ai.astrateam.net",
			},
		},
	}
	cfg.Normalize()

	tokens := store.NewFileStore(cfg.TokensDir(), nil)
	backend := &fakeBackend{
		secrets: map[string]string{
			"CLAUDE_SIGNING_PRIVATE_KEY": "TEST-SIGNING-KEY-MATERIAL",
			"CLAUDE_SIGNING_PUBLIC_KEY":  "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAItest claude@ai.astrateam.net",
		},
	}

	// First sync mints session and writes signing key.
	res1, err := vault.Sync(context.Background(), cfg, tokens, backend, nil)
	if err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	if len(res1) != 1 || res1[0].SessionID != "claude-sess-1" {
		t.Fatalf("unexpected sync result: %+v", res1)
	}
	if backend.created[0].OnBehalfOf != "claude@ai.astrateam.net" {
		t.Fatalf("expected onBehalfOf, got %+v", backend.created[0])
	}
	tok, err := tokens.Get("claude")
	if err != nil || tok != "agv_tok_claude" {
		t.Fatalf("stored token = (%q, %v)", tok, err)
	}
	if _, err := os.Stat(res1[0].SigningKey); err != nil {
		t.Fatalf("signing key missing: %v", err)
	}

	// Second sync revokes the first session before minting a new one.
	res2, err := vault.Sync(context.Background(), cfg, tokens, backend, nil)
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	if res2[0].RevokedPrevID != "claude-sess-1" {
		t.Fatalf("expected previous session revoked, got %+v", res2[0])
	}
	if !slices.Equal(backend.revoked, []string{"claude-sess-1"}) {
		t.Fatalf("revoked = %v", backend.revoked)
	}

	// Revoke clears the recorded session and deletes the token.
	revoked, err := vault.Revoke(context.Background(), cfg, tokens, backend, nil)
	if err != nil || !slices.Equal(revoked, []string{"claude"}) {
		t.Fatalf("Revoke = (%v, %v)", revoked, err)
	}
	if _, err := tokens.Get("claude"); err == nil {
		t.Fatalf("expected token deleted after revoke")
	}
}
