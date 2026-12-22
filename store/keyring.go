package store

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zalando/go-keyring"
)

// KeyringStore stores session tokens in the OS keyring (macOS Keychain,
// Windows Credential Manager, or Linux Secret Service).
type KeyringStore struct {
	service string
}

// NewKeyringStore creates a KeyringStore scoped to service.
func NewKeyringStore(service string) *KeyringStore {
	if service == "" {
		service = "aios-vault"
	}
	return &KeyringStore{service: service}
}

func accountFor(agent string) string {
	return "session:" + agent
}

// Get fetches agent's session token from the OS keyring.
func (k *KeyringStore) Get(agent string) (string, error) {
	val, err := keyring.Get(k.service, accountFor(agent))
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return "", fmt.Errorf("%w: keyring %s/%s", ErrNotFound, k.service, accountFor(agent))
		}
		return "", fmt.Errorf("read keyring %s/%s: %w", k.service, accountFor(agent), err)
	}
	tok := strings.TrimSpace(val)
	if tok == "" {
		return "", fmt.Errorf("%w: empty keyring entry %s/%s", ErrNotFound, k.service, accountFor(agent))
	}
	return tok, nil
}

// Set stores agent's session token in the OS keyring.
func (k *KeyringStore) Set(agent, token string) error {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return errors.New("refusing to store empty session token")
	}
	if err := keyring.Set(k.service, accountFor(agent), tok); err != nil {
		return fmt.Errorf("write keyring %s/%s: %w", k.service, accountFor(agent), err)
	}
	return nil
}

// Delete removes agent's session token from the OS keyring if present.
func (k *KeyringStore) Delete(agent string) error {
	err := keyring.Delete(k.service, accountFor(agent))
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("delete keyring %s/%s: %w", k.service, accountFor(agent), err)
	}
	return nil
}

// Describe returns a human-readable description of the keyring entry.
func (k *KeyringStore) Describe(agent string) string {
	return "keyring:" + k.service + "/" + accountFor(agent)
}
