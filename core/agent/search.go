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

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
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
	path := "."
	outside := filepath.IsAbs(args.Path)
	if outside {
		if err := outsideDenied(spec, args.Path); err != nil {
			return "", fmt.Errorf("search %q: %w", args.Path, err)
		}
		spec.Worktree, err = resolveExisting(args.Path, 0)
		if err != nil {
			return "", fmt.Errorf("search %q: %w", args.Path, err)
		}
	} else {
		root, rel, err := checkedPath(spec.Worktree, args.Path)
		if err != nil {
			return "", err
		}
		root.Close()
		path = rel
	}
	files, err := searchFiles(ctx, spec, path)
	if err != nil {
		if outside {
			return "", fmt.Errorf("search %q: %w; use list_dir and read_file to read this directory", args.Path, err)
		}
		return "", err
	}
	if outside {
		spec.Worktree = args.Path
	}
	return searchMatches(ctx, spec, args, files, pattern, outside)
}

func searchMatches(ctx context.Context, spec Spec, args toolArguments, files []string, pattern *regexp.Regexp, outside bool) (string, error) {
	var out strings.Builder
	count, excluded := 0, 0
	for _, name := range files {
		if count >= args.Max {
			break
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		text, err := searchFile(spec, name, args.Glob, pattern, args.Max-count, outside)
		if err != nil {
			var denied pathDenial
			if outside && errors.As(err, &denied) {
				excluded++
				continue
			}
			return "", err
		}
		count += len(text)
		for _, line := range text {
			out.WriteString(line)
		}
	}
	if excluded > 0 {
		fmt.Fprintf(&out, "[excluded %d denied files]\n", excluded)
	}
	return out.String(), nil
}

func searchFiles(ctx context.Context, spec Spec, path string) ([]string, error) {
	var names, ignored bytes.Buffer
	// -t keeps the listing to the worktree: an index path it cannot read is tagged R.
	err := spec.commands().ReadGit(ctx, spec.Worktree, &names, "--literal-pathspecs", "ls-files", "-z", "-t", "--cached", "--deleted", "--others", "--exclude-standard", "--", filepath.ToSlash(path))
	if err != nil {
		return nil, fmt.Errorf("list searchable files: %w", err)
	}
	// --exclude-standard above filters only untracked files, not ignored tracked files.
	err = spec.commands().ReadGit(ctx, spec.Worktree, &ignored, "--literal-pathspecs", "ls-files", "-z", "--cached", "--ignored", "--exclude-standard", "--", filepath.ToSlash(path))
	if err != nil {
		return nil, fmt.Errorf("list ignored tracked files: %w", err)
	}
	excluded := make(map[string]bool)
	for _, name := range strings.Split(ignored.String(), "\x00") {
		excluded[name] = true
	}
	// Each -t entry is one tag, a space, then the path; a deleted path also keeps its cached entry.
	deleted := make(map[string]bool)
	var files []string
	for _, entry := range strings.Split(names.String(), "\x00") {
		tag, name, tagged := strings.Cut(entry, " ")
		if !tagged || len(tag) != 1 {
			continue
		}
		if tag == "R" {
			deleted[name] = true
		} else if !excluded[name] {
			files = append(files, name)
		}
	}
	files = slices.DeleteFunc(files, func(name string) bool { return deleted[name] })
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

func searchFile(spec Spec, name, glob string, pattern *regexp.Regexp, remaining int, outside bool) (matches []string, err error) {
	if !searchName(name, glob) {
		return nil, nil
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("search %q: %w", name, err)
		}
	}()
	var root *os.Root
	var path string
	if outside {
		name = strings.TrimRight(spec.Worktree, string(filepath.Separator)) + string(filepath.Separator) + filepath.FromSlash(name)
		root, path, err = outsideReadPath(spec, name)
	} else {
		root, path, err = checkedPath(spec.Worktree, name)
	}
	if err != nil {
		var denied pathDenial
		if !outside && errors.As(err, &denied) {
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
		// Resolving a worktree link would select a different path than the committed diff.
		argv = append(argv, strings.ReplaceAll(args.Path, "\\", "/"))
	}
	out := countedOutput{limit: 512 << 10}
	if err := spec.commands().ReadGit(ctx, spec.Worktree, &out, argv...); err != nil {
		return "", fmt.Errorf("read candidate diff: %w", err)
	}
	return out.result(), nil
}

func (commandExecutor) ReadGit(ctx context.Context, worktree string, out io.Writer, args ...string) (err error) {
	git, err := gitops.Executable()
	if err != nil {
		return err
	}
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
	cmd := exec.CommandContext(ctx, git, argv...)
	cmd.Env = append(gate.Environment(nil), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1")
	cmd.Stdout = out
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, stderr.String())
	}
	return nil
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
