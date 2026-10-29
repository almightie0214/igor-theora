package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
)

func (e *Engine) gateGoRoot(ctx context.Context, dir string, argv, env []string) (string, error) {
	return goBuildRoot(ctx, dir, argv, env, func(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
		report, err := e.deps.Gate.Run(ctx, dir, [][]string{argv}, opts)
		if err != nil {
			return gate.CommandResult{}, err
		}
		if !report.Passed || len(report.Commands) != 1 {
			return gate.CommandResult{}, fmt.Errorf("Go toolchain query did not complete successfully")
		}
		return report.Commands[0], nil
	})
}

func goBuildRoot(ctx context.Context, dir string, argv, env []string, run func(context.Context, string, []string, gate.Options) (gate.CommandResult, error)) (string, error) {
	return config.GoBuildRoot(dir, argv, env, func(work string, query, environment []string) (string, error) {
		values := make(map[string]string, len(environment))
		for _, entry := range environment {
			name, value, ok := strings.Cut(entry, "=")
			if ok {
				values[name] = value
			}
		}
		// The query is not a compilation and must not invoke the callback again.
		result, err := run(ctx, work, query, gate.Options{Env: values})
		if err != nil {
			return "", err
		}
		if result.ExitCode != 0 || result.StdoutTruncated || result.StderrTruncated || result.Skipped != "" {
			return "", fmt.Errorf("Go toolchain query failed: exit %d, stdout truncated %t, stderr truncated %t: %s", result.ExitCode, result.StdoutTruncated, result.StderrTruncated, result.Stderr)
		}
		return string(result.Stdout), nil
	})
}
