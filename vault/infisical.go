package vault

import (
	"context"
	"fmt"
	"io"

	infisical "github.com/infisical/go-sdk"
)

// InfisicalBackend implements Backend on top of the official Infisical Go SDK.
type InfisicalBackend struct {
	client infisical.InfisicalClientInterface
}

// NewInfisicalBackend authenticates to siteURL with Universal Auth and returns
// a ready Backend.
func NewInfisicalBackend(ctx context.Context, siteURL string, creds Credentials) (*InfisicalBackend, error) {
	autoRefresh := false
	client := infisical.NewInfisicalClient(ctx, infisical.Config{
		SiteUrl:          siteURL,
		AutoTokenRefresh: &autoRefresh,
		SilentMode:       true,
		LogWriter:        io.Discard,
	})
	if _, err := client.Auth().UniversalAuthLogin(creds.ClientID, creds.ClientSecret); err != nil {
		return nil, fmt.Errorf("infisical universal auth login: %w", err)
	}
	return &InfisicalBackend{client: client}, nil
}

// CreateSession mints a new Infisical Agent Vault session (optionally on behalf
// of a delegated user email).
func (b *InfisicalBackend) CreateSession(_ context.Context, req *SessionRequest) (*Session, error) {
	opts := infisical.AgentVaultCreateSessionOptions{
		ProjectID:    req.ProjectID,
		AccessBundle: req.AccessBundle,
		TTL:          req.TTL,
		Label:        req.Label,
	}
	if req.OnBehalfOf != "" {
		opts.OnBehalfOf = &infisical.AgentVaultOnBehalfOf{
			UserEmail: req.OnBehalfOf,
		}
	}
	created, err := b.client.AgentVault().Sessions().Create(opts)
	if err != nil {
		return nil, fmt.Errorf("create agent vault session: %w", err)
	}
	label := ""
	if created.Label != nil {
		label = *created.Label
	}
	return &Session{
		ID:        created.ID,
		Label:     label,
		Token:     created.Token,
		ExpiresAt: created.ExpiresAt,
		CreatedAt: created.CreatedAt,
	}, nil
}

// RevokeSession revokes an Infisical Agent Vault session by ID (idempotent).
func (b *InfisicalBackend) RevokeSession(_ context.Context, sessionID string) error {
	if _, err := b.client.AgentVault().Sessions().Revoke(sessionID); err != nil {
		return fmt.Errorf("revoke agent vault session %s: %w", sessionID, err)
	}
	return nil
}

// ListSecrets returns all secrets at (projectID, environment, secretPath) as a
// key/value map.
func (b *InfisicalBackend) ListSecrets(_ context.Context, projectID, environment, secretPath string) (map[string]string, error) {
	res, err := b.client.Secrets().ListSecrets(infisical.ListSecretsOptions{
		ProjectID:   projectID,
		Environment: environment,
		SecretPath:  secretPath,
	})
	if err != nil {
		return nil, fmt.Errorf("list secrets at %s:%s: %w", environment, secretPath, err)
	}
	out := make(map[string]string, len(res.Secrets))
	for i := range res.Secrets {
		out[res.Secrets[i].SecretKey] = res.Secrets[i].SecretValue
	}
	return out, nil
}
