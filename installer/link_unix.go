//go:build unix

package installer

import (
	"fmt"
	"os"
	"path/filepath"
)

func installShim(target, dst string) error {
	dir := filepath.Dir(dst)
	tmp := filepath.Join(dir, fmt.Sprintf(".aios-vault-link-%d-%s", os.Getpid(), filepath.Base(dst)))
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return fmt.Errorf("create symlink %s -> %s: %w", tmp, target, err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace %s: %w", dst, err)
	}
	return nil
}
