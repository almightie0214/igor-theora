package gitops

import (
	"context"
	"fmt"
	"os/exec"
)

// CommandResult records one child invocation. ExitCode is -1 if it never started.
// Git diagnostics may contain credentials: callers must not log its Stderr.
// Each stream retains at most the requested limit while draining all output.
type CommandResult struct {
	Argv           []string
	ExitCode       int
	Stdout, Stderr string
}

func runCommand(ctx context.Context, cmd *exec.Cmd, limit int, operation string) (CommandResult, bool, error) {
	result := CommandResult{Argv: append([]string(nil), cmd.Args...), ExitCode: -1}
	out, diag := &commandOutput{limit: limit}, &commandOutput{limit: limit}
	cmd.Stdout, cmd.Stderr = out, diag
	err := cmd.Run()
	result.Stdout, result.Stderr = out.data.String(), diag.data.String()
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		err = fmt.Errorf("%s: %w", operation, err)
	}
	return result, out.truncated || diag.truncated, err
}
