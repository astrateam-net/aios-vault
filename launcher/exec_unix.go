//go:build unix

package launcher

import (
	"context"
	"fmt"
	"os/exec"
	"syscall"
)

type nativeExecutor struct{}

func (nativeExecutor) Exec(_ context.Context, binary string, args, env []string) error {
	resolved, err := exec.LookPath(binary)
	if err != nil {
		return fmt.Errorf("resolve executable %q: %w", binary, err)
	}
	argv := make([]string, 0, len(args)+1)
	argv = append(argv, resolved)
	argv = append(argv, args...)
	if err := syscall.Exec(resolved, argv, env); err != nil { //nolint:gosec // intentional exec of configured binary
		return fmt.Errorf("exec %s: %w", resolved, err)
	}
	return nil
}
