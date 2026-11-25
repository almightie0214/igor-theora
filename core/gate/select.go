package gate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type FileChange struct {
	Status string // "M" or "D"
	Path   string
}

// CommandInput is one command's changes, always added packages, and prior failure units.
type CommandInput struct {
	Changes  []FileChange
	Packages []string // Always added after affected selection; ignored by All.
	Units    []string
}

// CommandInput resolves the effective input for command i, falling back to Run-level changes when Input is nil.
func (o Options) CommandInput(i int) CommandInput {
	if i >= 0 && i < len(o.CommandOptions) && o.CommandOptions[i].Input != nil {
		return *o.CommandOptions[i].Input
	}
	return CommandInput{Changes: o.Changes}
}

func changePaths(changes []FileChange) []string {
	if len(changes) == 0 {
		return nil
	}
	paths := make([]string, len(changes))
	for i, change := range changes {
		paths[i] = change.Path
	}
	return paths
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
	steps           int
	pathSkipped     []bool
	usesAffected    []bool
	usesChangedFile []bool
	changes         [][]FileChange
	units           [][]string
	packages        [][]string
}

func prepareSelection(ctx context.Context, dir string, commands [][]string, opts Options, report *Report) (runSelection, error) {
	n := len(commands)
	sel := runSelection{
		pathSkipped:     make([]bool, n),
		usesAffected:    make([]bool, n),
		usesChangedFile: make([]bool, n),
		changes:         make([][]FileChange, n),
		units:           make([][]string, n),
		packages:        make([][]string, n),
	}
	anyAffected := false
	var selectorKeys []string
	selectorFiles := make(map[string][]string)
	cmdKeys := make([]string, n)
	cmdInputs := make([]CommandInput, n)
	for i, argv := range commands {
		cmd := commandOption(opts, i)
		in := opts.CommandInput(i)
		cmdInputs[i] = in
		sel.changes[i], sel.units[i], sel.pathSkipped[i] = filterCommandChanges(cmd, in, opts.All)
		if !cmd.LiteralArgs {
			sel.usesAffected[i] = slices.Contains(argv, "{affected}")
			sel.usesChangedFile[i] = slices.Contains(argv, "{changed-file}")
		}
		if sel.usesAffected[i] {
			anyAffected = true
			if !opts.All && !sel.pathSkipped[i] {
				paths := changePaths(in.Changes)
				key := strings.Join(paths, "\x00")
				cmdKeys[i] = key
				if _, exists := selectorFiles[key]; !exists {
					selectorKeys = append(selectorKeys, key)
					selectorFiles[key] = paths
				}
			}
		}
	}
	sel.steps = n + len(selectorKeys)
	if !anyAffected {
		return sel, nil
	}
	if len(opts.Affected) == 0 {
		return sel, fmt.Errorf("gate.json: {affected} without affected")
	}
	if opts.All {
		report.Affected = []string{"./..."}
		for i := range commands {
			if sel.usesAffected[i] {
				sel.packages[i] = []string{"./..."}
			}
		}
		return sel, nil
	}
	selectedByKey := make(map[string][]string, len(selectorKeys))
	for _, key := range selectorKeys {
		selected, err := runAffectedSelector(ctx, dir, opts, selectorFiles[key], report, sel.steps)
		if err != nil {
			return sel, err
		}
		selectedByKey[key] = selected
	}
	assignAffectedPackages(&sel, commands, cmdKeys, cmdInputs, selectedByKey, report)
	return sel, nil
}

func runAffectedSelector(ctx context.Context, dir string, opts Options, files []string, report *Report, steps int) ([]string, error) {
	input := opts
	input.Stdin = strings.Join(files, "\n")
	if len(files) > 0 {
		input.Stdin += "\n"
	}
	p := newCommandProgress(opts, opts.Affected, len(report.Commands)+1, steps, nil, false)
	result, err := RunCommand(ctx, dir, opts.Affected, input)
	result.Selector = true
	report.Commands = append(report.Commands, result)
	p.emit(&report.Commands[len(report.Commands)-1])
	if err != nil {
		return nil, err
	}
	if result.StdoutTruncated {
		return nil, fmt.Errorf("affected command output truncated")
	}
	var selected []string
	for _, line := range strings.Split(string(result.Stdout), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line != "" {
			selected = append(selected, line)
		}
	}
	return selected, nil
}

func assignAffectedPackages(sel *runSelection, commands [][]string, cmdKeys []string, inputs []CommandInput, selectedByKey map[string][]string, report *Report) {
	report.Affected = []string{}
	assigned := 0
	for i := range commands {
		if !sel.usesAffected[i] || sel.pathSkipped[i] {
			continue
		}
		pkgs := addPackages(append([]string(nil), selectedByKey[cmdKeys[i]]...), inputs[i].Packages)
		sel.packages[i] = pkgs
		if assigned == 0 {
			report.Affected = append(report.Affected, pkgs...)
		} else {
			report.Affected = addPackages(report.Affected, pkgs)
		}
		assigned++
	}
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

func addPackages(selected, additional []string) []string {
	if len(additional) == 0 {
		return selected
	}
	seen := make(map[string]bool)
	for _, pkg := range append(selected, additional...) {
		seen[pkg] = true
	}
	selected = selected[:0]
	for pkg := range seen {
		selected = append(selected, pkg)
	}
	sort.Strings(selected)
	return selected
}

func expandAffected(argv, packages []string) ([]string, bool) {
	var expanded []string
	uses := false
	for _, arg := range argv {
		if arg == "{affected}" {
			expanded = append(expanded, packages...)
			uses = true
		} else {
			expanded = append(expanded, arg)
		}
	}
	return expanded, uses
}

func expandCommandArgs(argv, packages []string, changedPath string, literal bool) []string {
	if literal {
		return argv
	}
	expanded, _ := expandAffected(argv, packages)
	if changedPath == "" {
		return expanded
	}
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
