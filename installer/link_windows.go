//go:build windows

package installer

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// installShim creates a hard link on Windows (no admin or Developer Mode
// required) and falls back to copying the executable across volumes.
func installShim(target, dst string) error {
	_ = os.Remove(dst)
	if err := os.Link(target, dst); err == nil {
		return nil
	}
	src, err := os.Open(target) //nolint:gosec // resolved self executable path
	if err != nil {
		return fmt.Errorf("open %s: %w", target, err)
	}
	defer func() { _ = src.Close() }()

	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".aios-vault-shim-*.exe")
	if err != nil {
		return fmt.Errorf("create temp shim in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("copy shim: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close shim: %w", err)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return fmt.Errorf("install shim %s: %w", dst, err)
	}
	cleanup = false
	return nil
}
