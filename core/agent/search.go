package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

func searchTool(ctx context.Context, spec Spec, args toolArguments) (string, error) {
	pattern, err := regexp.Compile(args.Pattern)
	if err != nil {
		return "", fmt.Errorf("invalid search pattern: %w", err)
	}
	if args.Path == "" {
		args.Path = "."
	}
	if args.Max < 0 {
		return "", fmt.Errorf("max must be positive")
	}
	if args.Max == 0 {
		args.Max = 200
	}
	if _, err = filepath.Match(args.Glob, ""); err != nil {
		return "", fmt.Errorf("invalid glob: %w", err)
	}
	root, path, err := checkedPath(spec.Worktree, args.Path)
	if err != nil {
		return "", err
	}
	root.Close()
	files, err := searchFiles(ctx, spec, path)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	count := 0
	for _, name := range files {
		if count >= args.Max {
			break
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		text, err := searchFile(spec.Worktree, name, args.Glob, pattern, args.Max-count)
		if err != nil {
			return "", fmt.Errorf("search %q: %w", name, err)
		}
		count += len(text)
		for _, line := range text {
			out.WriteString(line)
		}
	}
	return out.String(), nil
}

func searchFiles(ctx context.Context, spec Spec, path string) ([]string, error) {
	var names, ignored bytes.Buffer
	err := spec.commands().ReadGit(ctx, spec.Worktree, &names, "--literal-pathspecs", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", filepath.ToSlash(path))
	if err != nil {
		return nil, fmt.Errorf("list searchable files: %w", err)
	}
	// --exclude-standard affects untracked entries only in the command above;
	// explicitly remove tracked files that now match ignore rules as well.
	err = spec.commands().ReadGit(ctx, spec.Worktree, &ignored, "--literal-pathspecs", "ls-files", "-z", "--cached", "--ignored", "--exclude-standard", "--", filepath.ToSlash(path))
	if err != nil {
		return nil, fmt.Errorf("list ignored tracked files: %w", err)
	}
	excluded := make(map[string]bool)
	for _, name := range strings.Split(ignored.String(), "\x00") {
		excluded[name] = true
	}
	var files []string
	for _, name := range strings.Split(names.String(), "\x00") {
		if !excluded[name] {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

func searchName(name, glob string) bool {
	if glob == "" {
		return true
	}
	match, _ := filepath.Match(filepath.FromSlash(glob), filepath.FromSlash(name))
	baseMatch, _ := filepath.Match(glob, filepath.Base(name))
	return match || baseMatch
}

func searchFile(worktree, name, glob string, pattern *regexp.Regexp, remaining int) ([]string, error) {
	if !searchName(name, glob) {
		return nil, nil
	}
	root, path, err := checkedPath(worktree, name)
	if err != nil {
		var denied pathDenial
		if errors.As(err, &denied) {
			return nil, nil
		}
		return nil, err
	}
	defer root.Close()
	data, err := readText(root, path)
	if err != nil {
		var binary binaryTextError
		if errors.As(err, &binary) {
			return nil, nil
		}
		return nil, err
	}
	return searchLines(name, pattern, string(data), remaining), nil
}

func searchLines(name string, pattern *regexp.Regexp, data string, remaining int) []string {
	var matches []string
	for i, line := range strings.Split(data, "\n") {
		if len(matches) >= remaining {
			break
		}
		if pattern.MatchString(line) {
			matches = append(matches, fmt.Sprintf("%s:%d:%s\n", name, i+1, line))
		}
	}
	return matches
}

func diffTool(ctx context.Context, spec Spec, args toolArguments) (string, error) {
	if spec.BaseCommit == "" || spec.CandidateCommit == "" {
		return "", fmt.Errorf("diff requires base and candidate commits")
	}
	bases := append([]string{spec.BaseCommit}, spec.DiffBases...)
	from := args.From
	if from == "" {
		from = spec.BaseCommit
	}
	to := spec.CandidateCommit
	if args.To != "" {
		if !slices.Contains(spec.DiffRanges, DiffRange{From: from, To: args.To}) {
			return "", fmt.Errorf("diff from/to must be an authorized pair")
		}
		to = args.To
	} else if !slices.Contains(bases, from) {
		return "", fmt.Errorf("diff from must be one of: %s", strings.Join(bases, ", "))
	}
	argv := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--end-of-options", from + ".." + to, "--"}
	if args.Path != "" {
		root, _, err := checkedPath(spec.Worktree, args.Path)
		if err != nil {
			return "", err
		}
		root.Close()
		// Diff reads committed paths, not the resolved worktree link target.
		argv = append(argv, strings.ReplaceAll(args.Path, "\\", "/"))
	}
	out := countedOutput{limit: 512 << 10}
	if err := spec.commands().ReadGit(ctx, spec.Worktree, &out, argv...); err != nil {
		return "", fmt.Errorf("read candidate diff: %w", err)
	}
	return out.result(), nil
}

func (commandExecutor) ReadGit(ctx context.Context, worktree string, out io.Writer, args ...string) (err error) {
	hooks, err := os.MkdirTemp("", "theora-agent-hooks-")
	if err != nil {
		return fmt.Errorf("create temporary hooks directory: %w", err)
	}
	defer func() {
		if removeErr := os.RemoveAll(hooks); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("remove temporary hooks directory: %w", removeErr))
		}
	}()
	argv := append([]string{"-C", worktree, "-c", "core.hooksPath=" + hooks, "-c", "commit.gpgsign=false", "-c", "advice.detachedHead=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", argv...)
	allowed := strings.Fields("PATH HOME USERPROFILE SystemRoot TEMP TMP TMPDIR")
	for _, name := range allowed {
		if value, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1")
	cmd.Stdout = out
	return cmd.Run()
}

type countedOutput struct {
	data         []byte
	limit, total int
}

func (out *countedOutput) Write(data []byte) (int, error) {
	count := min(len(data), out.limit-len(out.data))
	out.data = append(out.data, data[:count]...)
	out.total += len(data)
	return len(data), nil
}

func (out *countedOutput) result() string {
	text := string(out.data)
	if out.total <= out.limit {
		return text
	}
	kept := len(out.data)
	for {
		kept = outputBoundary(text, kept)
		marker := fmt.Sprintf("\n[truncated %d bytes]", out.total-kept)
		next := max(0, out.limit-len(marker))
		if next >= kept {
			return text[:kept] + marker
		}
		kept = next
	}
}
