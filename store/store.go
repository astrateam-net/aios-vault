// Package store provides pluggable storage backends for Agent Vault session
// tokens and SSH commit-signing key files.
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/astrateam-net/aios-vault/config"
)

// ErrNotFound is returned when no session token exists for the requested agent.
var ErrNotFound = errors.New("session token not found")

// TokenStore persists and retrieves per-agent Agent Vault session tokens.
type TokenStore interface {
	Get(agent string) (string, error)
	Set(agent, token string) error
	Delete(agent string) error
	Describe(agent string) string
}

// New builds the TokenStore configured by cfg, honoring per-agent TokenFile
// overrides (such as tmpfs mounts at /run/astra-av/<agent>.token) ahead of the
// default backend.
func New(cfg *config.Config) (TokenStore, error) {
	overrides := make(map[string]string)
	for name := range cfg.Agents {
		if tf := cfg.Agents[name].TokenFile; tf != "" {
			overrides[name] = tf
		}
	}

	var base TokenStore
	switch cfg.Store.Backend {
	case "", "file":
		base = NewFileStore(cfg.TokensDir(), nil)
	case "keyring":
		base = NewKeyringStore(cfg.Store.Service)
	default:
		return nil, fmt.Errorf("unsupported store backend %q", cfg.Store.Backend)
	}

	if len(overrides) == 0 {
		return base, nil
	}
	return &overrideStore{
		overrides:    NewFileStore(cfg.TokensDir(), overrides),
		overrideKeys: overrides,
		fallback:     base,
	}, nil
}

type overrideStore struct {
	overrides    *FileStore
	overrideKeys map[string]string
	fallback     TokenStore
}

func (s *overrideStore) Get(agent string) (string, error) {
	if _, ok := s.overrideKeys[agent]; ok {
		return s.overrides.Get(agent)
	}
	return s.fallback.Get(agent)
}

func (s *overrideStore) Set(agent, token string) error {
	if _, ok := s.overrideKeys[agent]; ok {
		return s.overrides.Set(agent, token)
	}
	return s.fallback.Set(agent, token)
}

func (s *overrideStore) Delete(agent string) error {
	if _, ok := s.overrideKeys[agent]; ok {
		return s.overrides.Delete(agent)
	}
	return s.fallback.Delete(agent)
}

func (s *overrideStore) Describe(agent string) string {
	if _, ok := s.overrideKeys[agent]; ok {
		return s.overrides.Describe(agent)
	}
	return s.fallback.Describe(agent)
}

// WriteKeyPair atomically writes a signing-only private key (0600) and optional
// public key (0644) to disk.
func WriteKeyPair(privPath, pubPath string, privPEM, pubKey []byte) error {
	priv := strings.TrimSpace(string(privPEM))
	if priv == "" {
		return errors.New("private signing key is empty")
	}
	if err := writeFileAtomic(privPath, []byte(priv+"\n"), 0o600); err != nil {
		return fmt.Errorf("write private signing key: %w", err)
	}
	if pubPath != "" && strings.TrimSpace(string(pubKey)) != "" {
		pub := strings.TrimSpace(string(pubKey))
		if err := writeFileAtomic(pubPath, []byte(pub+"\n"), 0o644); err != nil {
			return fmt.Errorf("write public signing key: %w", err)
		}
	}
	return nil
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".aios-vault-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return fmt.Errorf("rename temp file to %s: %w", dst, err)
	}
	cleanup = false
	return nil
}
