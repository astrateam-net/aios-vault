//go:build windows

package launcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
)

type nativeExecutor struct{}

func (nativeExecutor) Exec(ctx context.Context, binary string, args, env []string) error {
	resolved, err := exec.LookPath(binary)
	if err != nil {
		return fmt.Errorf("resolve executable %q: %w", binary, err)
	}
	cmd := exec.CommandContext(ctx, resolved, args...) //nolint:gosec // intentional exec of configured binary
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	defer signal.Stop(sigCh)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", resolved, err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range sigCh {
			if cmd.Process != nil {
				_ = cmd.Process.Signal(os.Interrupt)
			}
		}
	}()

	err = cmd.Wait()
	signal.Stop(sigCh)
	close(sigCh)
	<-done

	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return &ExitCodeError{Code: exitErr.ExitCode()}
		}
		return fmt.Errorf("wait %s: %w", resolved, err)
	}
	return nil
}
