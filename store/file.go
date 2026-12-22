package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileStore stores each agent's session token in a mode-0600 file.
type FileStore struct {
	dir       string
	overrides map[string]string
}

// NewFileStore constructs a FileStore rooted at dir with optional per-agent
// explicit file paths.
func NewFileStore(dir string, overrides map[string]string) *FileStore {
	cp := make(map[string]string, len(overrides))
	for k, v := range overrides {
		cp[k] = v
	}
	return &FileStore{dir: dir, overrides: cp}
}

func (f *FileStore) pathFor(agent string) string {
	if p, ok := f.overrides[agent]; ok && p != "" {
		return p
	}
	return filepath.Join(f.dir, agent+".token")
}

// Get reads the session token for agent from disk.
func (f *FileStore) Get(agent string) (string, error) {
	p := f.pathFor(agent)
	raw, err := os.ReadFile(p) //nolint:gosec // configured token path
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: %s", ErrNotFound, p)
		}
		return "", fmt.Errorf("read token file %s: %w", p, err)
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		return "", fmt.Errorf("%w: empty token file %s", ErrNotFound, p)
	}
	return tok, nil
}

// Set atomically writes token for agent with mode 0600.
func (f *FileStore) Set(agent, token string) error {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return errors.New("refusing to store empty session token")
	}
	return writeFileAtomic(f.pathFor(agent), []byte(tok+"\n"), 0o600)
}

// Delete removes the stored token file for agent if present.
func (f *FileStore) Delete(agent string) error {
	err := os.Remove(f.pathFor(agent))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete token file: %w", err)
	}
	return nil
}

// Describe returns a human-readable description of where agent's token lives.
func (f *FileStore) Describe(agent string) string {
	return "file:" + f.pathFor(agent)
}
