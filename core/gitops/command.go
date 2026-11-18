package gitops

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

type CommandResult struct {
	Argv           []string
	ExitCode       int
	Stdout, Stderr string
}

func runCommand(ctx context.Context, cmd *exec.Cmd, limit int, operation string) (CommandResult, bool, error) {
	result := CommandResult{Argv: append([]string(nil), cmd.Args...), ExitCode: -1}
	out, diag := &commandOutput{limit: limit}, &commandOutput{limit: limit}
	if cmd.Stdout == nil {
		cmd.Stdout = out
	}
	cmd.Stderr = diag
	err := cmd.Run()
	result.Stdout, result.Stderr = out.data.String(), diag.data.String()
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if strings.HasPrefix(operation, "git ") {
		if err != nil {
			err = gitCommandError(operation, err, result.Stderr)
		}
		// Git filters can print command strings containing secrets.
		result.Stderr = ""
		diag.data.Reset()
	} else if err != nil {
		err = fmt.Errorf("%s: %w", operation, err)
	}
	return result, out.truncated || diag.truncated, err
}

func gitCommandError(operation string, err error, diag string) error {
	cause := gitCause(diag)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, exec.ErrWaitDelay) {
		cause = "timeout"
	}
	return fmt.Errorf("%s: %w (cause: %s)", operation, err, cause)
}
