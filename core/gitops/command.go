package gitops

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
)

func runCommand(ctx context.Context, cmd *exec.Cmd, limit int, operation string) ([]byte, bool, error) {
	out, diag := &commandOutput{limit: limit}, &commandOutput{limit: limit}
	if cmd.Stdout == nil {
		cmd.Stdout = out
	}
	cmd.Stderr = diag
	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		// Git filters can print secrets. Return only the classified cause.
		err = gitCommandError(operation, err, diag.data.String())
	}
	return out.data.Bytes(), out.truncated || diag.truncated, err
}

func gitCommandError(operation string, err error, diag string) error {
	cause := gitCause(diag)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, exec.ErrWaitDelay) {
		cause = "timeout"
	}
	return fmt.Errorf("%s: %w (cause: %s)", operation, err, cause)
}
