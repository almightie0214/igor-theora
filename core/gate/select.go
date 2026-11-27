package gate

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type FileChange struct {
	Status string // "M" or "D"
	Path   string
}

// CommandInput is one command's changes and prior failure units.
type CommandInput struct {
	Changes []FileChange
	Units   []string
}

// CommandInput resolves the effective input for command i, falling back to Run-level changes when Input is nil.
func (o Options) CommandInput(i int) CommandInput {
	if i >= 0 && i < len(o.CommandOptions) && o.CommandOptions[i].Input != nil {
		return *o.CommandOptions[i].Input
	}
	return CommandInput{Changes: o.Changes}
}

// MatchPaths evaluates ordered dir/ prefixes, ** globs, and ! negations against a repository-relative path.
func MatchPaths(patterns []string, file string) bool {
	if len(patterns) == 0 {
		return true
	}
	name := path.Clean(strings.ReplaceAll(file, `\`, "/"))
	name = strings.TrimPrefix(name, "./")
	matched := !hasPositivePattern(patterns)
	for _, pattern := range patterns {
		negate := strings.HasPrefix(pattern, "!")
		body := strings.TrimPrefix(pattern, "!")
		if matchPathPattern(body, name) {
			matched = !negate
		}
	}
	return matched
}

func hasPositivePattern(patterns []string) bool {
	for _, pattern := range patterns {
		if !strings.HasPrefix(pattern, "!") {
			return true
		}
	}
	return false
}

func matchPathPattern(pattern, file string) bool {
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(file, pattern)
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(file, "/"))
}

func matchSegments(pat, segs []string) bool {
	dp := make([]bool, len(segs)+1)
	dp[0] = true
	for i, p := range pat {
		if p == "**" {
			dp = advanceDoubleStar(dp, i > 0 && i == len(pat)-1)
			continue
		}
		dp = advanceSegment(dp, p, segs)
	}
	return dp[len(segs)]
}

func advanceDoubleStar(dp []bool, requireOne bool) []bool {
	next := make([]bool, len(dp))
	seen := false
	for j := 0; j < len(dp); j++ {
		if !requireOne {
			seen = seen || dp[j]
			next[j] = seen
			continue
		}
		if j > 0 {
			next[j] = seen
		}
		seen = seen || dp[j]
	}
	return next
}

func advanceSegment(dp []bool, pattern string, segs []string) []bool {
	next := make([]bool, len(dp))
	for j, seg := range segs {
		if !dp[j] {
			continue
		}
		if ok, err := path.Match(pattern, seg); err == nil && ok {
			next[j+1] = true
		}
	}
	return next
}

type runSelection struct {
	pathSkipped     []bool
	usesChangedFile []bool
	changes         [][]FileChange
	units           [][]string
}

func prepareSelection(commands [][]string, opts Options) runSelection {
	n := len(commands)
	sel := runSelection{
		pathSkipped:     make([]bool, n),
		usesChangedFile: make([]bool, n),
		changes:         make([][]FileChange, n),
		units:           make([][]string, n),
	}
	for i, argv := range commands {
		cmd := commandOption(opts, i)
		in := opts.CommandInput(i)
		sel.changes[i], sel.units[i], sel.pathSkipped[i] = filterCommandChanges(cmd, in, opts.All)
		if !cmd.LiteralArgs {
			sel.usesChangedFile[i] = slices.Contains(argv, "{changed-file}")
		}
	}
	return sel
}

func filterCommandChanges(cmd CommandOptions, in CommandInput, all bool) ([]FileChange, []string, bool) {
	if cmd.LiteralArgs || all || len(cmd.Paths) == 0 {
		return in.Changes, in.Units, false
	}
	var matched []FileChange
	for _, change := range in.Changes {
		if MatchPaths(cmd.Paths, change.Path) {
			matched = append(matched, change)
		}
	}
	return matched, in.Units, len(matched) == 0 && len(in.Units) == 0
}

func commandOption(opts Options, i int) CommandOptions {
	if i >= 0 && i < len(opts.CommandOptions) {
		return opts.CommandOptions[i]
	}
	return CommandOptions{}
}

func expandCommandArgs(argv []string, changedPath string, literal bool) []string {
	if literal || changedPath == "" {
		return argv
	}
	expanded := append([]string(nil), argv...)
	for i, arg := range expanded {
		if arg == "{changed-file}" {
			expanded[i] = changedPath
		}
	}
	return expanded
}

type changedFileWriter struct {
	baseDir  string
	ownedDir string
	paths    map[string]string
	files    []string
}

func (w *changedFileWriter) write(changes []FileChange, units []string) (string, error) {
	content := formatChangedFile(changes, units)
	if existing, ok := w.paths[content]; ok {
		return existing, nil
	}
	dir, err := w.dir()
	if err != nil {
		return "", err
	}
	name := filepath.Join(dir, fmt.Sprintf("changed-%d.txt", len(w.files)+1))
	abs, err := filepath.Abs(name)
	if err != nil {
		return "", fmt.Errorf("resolve changed-file path: %w", err)
	}
	if err := os.WriteFile(abs, []byte(content), 0600); err != nil {
		return "", fmt.Errorf("write changed-file: %w", err)
	}
	if w.paths == nil {
		w.paths = make(map[string]string)
	}
	w.paths[content] = abs
	w.files = append(w.files, abs)
	return abs, nil
}

func (w *changedFileWriter) dir() (string, error) {
	if w.baseDir != "" {
		if err := os.MkdirAll(w.baseDir, 0700); err != nil {
			return "", fmt.Errorf("create changed-file temp dir: %w", err)
		}
		return w.baseDir, nil
	}
	if w.ownedDir == "" {
		dir, err := os.MkdirTemp("", "theora-gate-*")
		if err != nil {
			return "", fmt.Errorf("create changed-file temp dir: %w", err)
		}
		w.ownedDir = dir
	}
	return w.ownedDir, nil
}

func (w *changedFileWriter) cleanup() error {
	if w.ownedDir != "" {
		return os.RemoveAll(w.ownedDir)
	}
	var err error
	for _, file := range w.files {
		if rmErr := os.Remove(file); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			err = errors.Join(err, rmErr)
		}
	}
	return err
}

func formatChangedFile(changes []FileChange, units []string) string {
	var b strings.Builder
	for _, change := range changes {
		status := "M"
		if change.Status == "D" {
			status = "D"
		}
		b.WriteString(status)
		b.WriteByte('\t')
		b.WriteString(change.Path)
		b.WriteByte('\n')
	}
	for _, unit := range units {
		b.WriteString("U\t")
		b.WriteString(unit)
		b.WriteByte('\n')
	}
	return b.String()
}
