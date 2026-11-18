package agent

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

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
	name := taskCommandName(argv[0])
	switch name {
	case "gh", "theora":
		return fmt.Errorf("direct %s commands are not available; use the engine and submit changes instead", name)
	case "git":
		return taskGitCommand(argv[1:])
	}
	return nil
}

func taskCommandName(executable string) string {
	name := strings.ToLower(path.Base(strings.ReplaceAll(executable, `\`, "/")))
	return strings.TrimSuffix(name, ".exe")
}

// implementerTestPolicy is deliberately separate from the shared command policy:
// candidate checks and other roles may still run whole-suite or repeated tests.
func implementerTestPolicy(argv []string) error {
	if taskCommandName(argv[0]) != "go" {
		return nil
	}
	args := argv[1:]
	if len(args) > 0 {
		switch {
		case (args[0] == "-C" || args[0] == "--C") && len(args) >= 2:
			args = args[2:]
		case strings.HasPrefix(args[0], "-C=") || strings.HasPrefix(args[0], "--C="):
			args = args[1:]
		}
	}
	if len(args) == 0 || args[0] != "test" || narrowGoTestArgs(args[1:]) {
		return nil
	}
	return fmt.Errorf("허용 형태: go [-C <dir>] test [flags] [packages] [flags]; -run <변경한 테스트 이름>을 정확히 한 번 지정하고 패키지에 ...을 쓰지 마세요. -run·-timeout은 값을 받으며 분리형·=형, -v·-race·-short·-failfast·-json은 값 없는 단독 형태만 허용합니다(-name·--name). 패키지 뒤 플래그 다음에 패키지를 다시 쓸 수 없습니다. 전체·반복 검사는 엔진이 한다")
}

func narrowGoTestArgs(args []string) bool {
	runs := 0
	packages, packagesClosed := false, false
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			if packages {
				packagesClosed = true
			}
			next, run, ok := goTestOption(args[i:])
			if !ok {
				return false
			}
			if run {
				runs++
			}
			i += next
			continue
		}
		if packagesClosed || strings.Contains(args[i], "...") {
			return false
		}
		packages = true
	}
	return runs == 1
}

func goTestOption(args []string) (next int, run, ok bool) {
	name, value, equal := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(args[0], "-"), "-"), "=")
	switch name {
	case "run", "timeout":
		if equal {
			return 0, name == "run", value != ""
		}
		if len(args) < 2 {
			return 0, false, false
		}
		return 1, name == "run", args[1] != ""
	case "v", "race", "short", "failfast", "json":
		return 0, false, !equal
	}
	return 0, false, false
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

// Only bare names absent from this host's PATH get file-tool guidance.
func runFileToolHint(executable string) string {
	if strings.ContainsAny(executable, `/\`) {
		return ""
	}
	switch taskCommandName(executable) {
	case "grep", "awk":
		return "search를 쓰세요(Go 정규식, path·glob 지정)."
	case "cat", "head", "tail", "sed":
		return "read_file을 쓰세요(offset·limit, 여러 파일은 paths)."
	case "ls":
		return "list_dir를 쓰세요."
	case "wc":
		return "read_file 머리의 전체 줄 수를 보세요."
	case "bash", "sh":
		return "이 run에는 POSIX 셸이 없다. 실행할 프로그램과 인자를 argv로 바로 넘긴다."
	case "pwd":
		return "경로는 worktree 기준 상대 경로다."
	}
	return ""
}

func runTool(ctx context.Context, spec Spec, argv []string, callID string) (string, bool) {
	if spec.Role == "checker" && !argvAllowed(argv, spec.RunAllow) {
		return "tool_denied: argv does not match run_allow", true
	}
	if err := validateTaskArgv(argv); err != nil {
		return "tool_error: " + err.Error(), false
	}
	if spec.Role == "implementer" {
		if hint := runFileToolHint(argv[0]); hint != "" {
			return "tool_error: " + hint, false
		}
	}
	spec.runArgv = append([]string(nil), argv...)
	if spec.RunOutputDir != "" {
		spec.OutputDir = spec.RunOutputDir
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
		if spec.Role == "implementer" {
			if err := implementerTestPolicy(argv); err != nil {
				return "tool_error: " + err.Error(), false
			}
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
	return runCommandTool(ctx, spec, argv, callID, opts)
}
