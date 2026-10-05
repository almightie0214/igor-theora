package agent

import (
	"context"
	"errors"
	"fmt"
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
	files, err := searchFiles(ctx, spec.Worktree, path)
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

func searchFiles(ctx context.Context, worktree, path string) ([]string, error) {
	cmd := readGit(ctx, worktree, "--literal-pathspecs", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", filepath.ToSlash(path))
	names, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list searchable files: %w", err)
	}
	// --exclude-standard affects untracked entries only in the command above;
	// explicitly remove tracked files that now match ignore rules as well.
	ignored, err := readGit(ctx, worktree, "--literal-pathspecs", "ls-files", "-z", "--cached", "--ignored", "--exclude-standard", "--", filepath.ToSlash(path)).Output()
	if err != nil {
		return nil, fmt.Errorf("list ignored tracked files: %w", err)
	}
	excluded := make(map[string]bool)
	for _, name := range strings.Split(string(ignored), "\x00") {
		excluded[name] = true
	}
	var files []string
	for _, name := range strings.Split(string(names), "\x00") {
		if !excluded[name] {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

func searchFile(worktree, name, glob string, pattern *regexp.Regexp, remaining int) ([]string, error) {
	if glob != "" {
		match, _ := filepath.Match(filepath.FromSlash(glob), filepath.FromSlash(name))
		baseMatch, _ := filepath.Match(glob, filepath.Base(name))
		if !match && !baseMatch {
			return nil, nil
		}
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
	var matches []string
	for i, line := range strings.Split(string(data), "\n") {
		if len(matches) >= remaining {
			break
		}
		if pattern.MatchString(line) {
			matches = append(matches, fmt.Sprintf("%s:%d:%s\n", name, i+1, line))
		}
	}
	return matches, nil
}

func diffTool(ctx context.Context, spec Spec) (string, error) {
	if spec.BaseCommit == "" || spec.CandidateCommit == "" {
		return "", fmt.Errorf("diff requires base and candidate commits")
	}
	cmd := readGit(ctx, spec.Worktree, "diff", "--no-ext-diff", "--no-textconv", "--end-of-options", spec.BaseCommit+".."+spec.CandidateCommit, "--")
	out := countedOutput{limit: 512 << 10}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("read candidate diff: %w", err)
	}
	return out.result(), nil
}

func readGit(ctx context.Context, worktree string, args ...string) *exec.Cmd {
	argv := append([]string{"-C", worktree, "-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "advice.detachedHead=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", argv...)
	allowed := strings.Fields("PATH HOME USERPROFILE SystemRoot TEMP TMP TMPDIR")
	for _, name := range allowed {
		if value, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1")
	return cmd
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
	if out.total <= out.limit {
		return string(out.data)
	}
	kept := len(out.data)
	for {
		marker := fmt.Sprintf("\n[truncated %d bytes]", out.total-kept)
		next := max(0, out.limit-len(marker))
		if next >= kept {
			return string(out.data[:kept]) + marker
		}
		kept = next
	}
}
