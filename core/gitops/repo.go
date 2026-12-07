package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const outputLimit = 1 << 20

type Repo struct {
	executable string
	lock       repoLock
}

// The registry needs a single path spelling to identify each project.
func PhysicalPath(path string) (string, error) {
	return physicalPath(path)
}

func gitExecutable() (string, error) { return Executable() }

// Executable defaults to Git so existing Git callers share the same lookup boundary.
func Executable(names ...string) (string, error) {
	name := "git"
	if len(names) > 0 {
		name = names[0]
	}
	return executablePath(name)
}

type commandOutput struct {
	data      bytes.Buffer
	limit     int
	truncated bool
}

func (b *commandOutput) Write(p []byte) (int, error) {
	n := len(p)
	if len(p) > b.limit-b.data.Len() {
		p = p[:b.limit-b.data.Len()]
		b.truncated = true
	}
	_, err := b.data.Write(p)
	return n, err
}

func gitEnvironment(extra []string, network bool) []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			env = append(env, entry)
		}
	}
	system := "GIT_CONFIG_NOSYSTEM=1"
	if network {
		system = "GIT_CONFIG_NOSYSTEM=0"
	}
	return append(append(env, "GIT_TERMINAL_PROMPT=0", system), extra...)
}

// An explicit stdout writer receives command data without affecting diagnostics.
func (r *Repo) executeGit(ctx context.Context, dir string, input io.Reader, env []string, stdout io.Writer, limit int, args ...string) ([]byte, bool, error) {
	i := gitSubcommand(args)
	if i == len(args) || (strings.HasPrefix(args[i], "-") && args[i] != "--version") {
		return nil, false, errors.New("git requires a subcommand, not global options")
	}
	class := classifyGit(args)
	operation := "git " + args[i]
	if class != gitNetwork {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		unlock, err := r.lock.Lock(ctx, class == gitWrite)
		if err != nil {
			return nil, false, gitCommandError(operation, err, "")
		}
		defer unlock()
	}
	if class == gitRead {
		env = append(append([]string(nil), env...), "GIT_OPTIONAL_LOCKS=0")
	}
	hooks, err := os.MkdirTemp("", "theora-hooks-")
	if err != nil {
		return nil, false, fmt.Errorf("create empty hooks directory: %w", err)
	}
	defer os.Remove(hooks)
	cmd := exec.CommandContext(ctx, r.executable, gitArguments(dir, hooks, args, class)...)
	cmd.WaitDelay = 5 * time.Second
	// Network commands may need credentials in Git for Windows' system gitconfig.
	cmd.Env = gitEnvironment(env, class == gitNetwork)
	cmd.Stdin, cmd.Stdout = input, stdout
	return runCommand(ctx, cmd, limit, operation)
}

func (r *Repo) run(ctx context.Context, dir string, input io.Reader, env []string, args ...string) ([]byte, error) {
	out, truncated, err := r.executeGit(ctx, dir, input, env, nil, outputLimit/2, args...)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, errors.New("git output exceeded capture limit")
	}
	return out, nil
}
