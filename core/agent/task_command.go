package agent

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
)

func validateTaskArgv(argv []string) error {
	if len(argv) == 0 || argv[0] == "" {
		return fmt.Errorf("argv must contain an executable")
	}
	for _, arg := range argv {
		if strings.ContainsRune(arg, 0) {
			return fmt.Errorf("argv must not contain NUL")
		}
	}
	return nil
}

// TaskCommandPolicy prevents direct accidental state changes, not script execution.
func TaskCommandPolicy(argv []string) error {
	if err := validateTaskArgv(argv); err != nil {
		return err
	}
	name := strings.ToLower(path.Base(strings.ReplaceAll(argv[0], `\`, "/")))
	name = strings.TrimSuffix(name, ".exe")
	switch name {
	case "gh", "theora":
		return fmt.Errorf("direct %s commands are not available; use the engine and submit changes instead", name)
	case "git":
		return taskGitCommand(argv[1:])
	}
	return nil
}

func taskGitCommand(args []string) error {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			blocked := strings.Fields("commit push checkout switch reset rebase merge cherry-pick am update-ref symbolic-ref branch tag worktree stash fetch pull bisect revert")
			if slices.Contains(blocked, strings.ToLower(arg)) {
				return fmt.Errorf("direct git %s is not available; edit files and submit for engine capture and synchronization", arg)
			}
			return nil
		}
		if arg == "--" {
			if i+1 < len(args) {
				return taskGitCommand(args[i+1:])
			}
			return fmt.Errorf("git requires a command after --")
		}
		next, err := taskGitOption(args[i:])
		if err != nil {
			return err
		}
		i += next
	}
	return nil
}

func taskGitOption(args []string) (int, error) {
	arg := args[0]
	for _, option := range []string{"-c", "-C", "--git-dir", "--work-tree", "--namespace", "--config-env"} {
		if arg == option {
			if len(args) < 2 || args[1] == "" {
				return 0, fmt.Errorf("git option %s requires a value", arg)
			}
			return 1, nil
		}
		separator := "="
		if len(option) == 2 {
			separator = ""
		}
		if strings.HasPrefix(arg, option+separator) {
			if len(arg) == len(option+separator) {
				return 0, fmt.Errorf("git option %s requires a value", arg)
			}
			return 0, nil
		}
	}
	flags := strings.Fields("--version --help -v -h --paginate --no-pager -p -P --bare --no-replace-objects --literal-pathspecs --glob-pathspecs --noglob-pathspecs --icase-pathspecs --no-optional-locks --no-lazy-fetch --no-advice")
	if slices.Contains(flags, arg) {
		return 0, nil
	}
	return 0, fmt.Errorf("unknown git global option %q; correct the argv", arg)
}

func runTool(ctx context.Context, spec Spec, argv []string, callID string) (string, bool) {
	if spec.Role == "checker" && !argvAllowed(argv, spec.RunAllow) {
		return "tool_denied: argv does not match run_allow", true
	}
	if err := validateTaskArgv(argv); err != nil {
		return "tool_error: " + err.Error(), false
	}
	argv, err := expandTempArgs(spec, argv)
	if err != nil {
		return toolFailure("run", err)
	}
	opts := gate.Options{OutputLimit: 1 << 20}
	if spec.Role == "checker" {
		opts.Timeout = spec.Limits.RunTimeout
		if opts.Timeout == 0 {
			opts.Timeout = 15 * time.Minute
		}
	} else {
		if err := TaskCommandPolicy(argv); err != nil {
			return "tool_error: " + err.Error(), false
		}
		opts.IdleTimeout = spec.RunIdleTimeout
		if opts.IdleTimeout == 0 {
			opts.IdleTimeout = 30 * time.Minute
		}
		opts.Clock, opts.TaskEnv = spec.Clock, true
	}
	if spec.TempDir != "" {
		opts.Env = map[string]string{"TMP": spec.TempDir, "TEMP": spec.TempDir, "TMPDIR": spec.TempDir}
	}
	argv, err = config.GoBuildArgs(spec.Worktree, argv, gate.Environment(opts.Env))
	if err != nil {
		return toolFailure("run", err)
	}
	opts.GoRoot = func(ctx context.Context, dir string, argv, env []string) (string, error) {
		return config.GoBuildRoot(dir, argv, env, func(dir string, query, env []string) (string, error) {
			lookupOpts := opts
			lookupOpts.GoRoot, lookupOpts.Stdin = nil, ""
			lookupOpts.Env = make(map[string]string, len(env))
			for _, item := range env {
				key, value, ok := strings.Cut(item, "=")
				if ok {
					lookupOpts.Env[key] = value
				}
			}
			result, err := spec.commands().RunCommand(ctx, dir, query, lookupOpts)
			if err != nil {
				return "", err
			}
			if result.ExitCode != 0 || result.StdoutTruncated || result.StderrTruncated {
				return "", fmt.Errorf("Go GOROOT lookup failed: exit %d, stdout truncated %t, stderr truncated %t: %s", result.ExitCode, result.StdoutTruncated, result.StderrTruncated, result.Stderr)
			}
			return string(result.Stdout), nil
		})
	}
	return runCommandTool(ctx, spec, argv, callID, opts)
}
