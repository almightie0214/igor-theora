package engine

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
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
)

func (e *Engine) runTemp(runID int64, kind string) string {
	if runID == 0 {
		return ""
	}
	return filepath.Join(e.deps.ProjectPath, ".theora", "tmp", fmt.Sprintf("run-%d-%s", runID, kind))
}

func (e *Engine) removeRunTemp(path string) {
	if err := os.RemoveAll(path); err != nil {
		e.deps.Logger.Warn("remove run temp", "path", path, "error", err)
	}
}

func (e *Engine) resetRunTemp(ctx context.Context) {
	dir := filepath.Join(e.deps.ProjectPath, ".theora", "tmp")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		e.deps.Logger.Warn("read run temp", "error", err)
		return
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".owner")
		if strings.HasPrefix(name, "run-") && (strings.HasSuffix(name, "-gate-base") || strings.HasSuffix(name, "-cli")) {
			if seen[name] {
				continue
			}
			seen[name] = true
			if err := e.deps.Git.RemoveWorktree(ctx, filepath.Join(dir, name), ""); err != nil {
				e.deps.Logger.Warn("remove run worktree", "path", name, "error", err)
			}
		} else if strings.HasPrefix(name, "run-") {
			e.removeRunTemp(filepath.Join(dir, entry.Name()))
		}
	}
}

func (e *Engine) removeGateBase(ctx context.Context, path string) error {
	cleanup, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return e.deps.Git.RemoveWorktree(cleanup, path, "")
}

func cliChain(provider string, fallback []codex.Target) bool {
	if slices.Contains(config.CLIProviders, provider) {
		return true
	}
	for _, target := range fallback {
		if slices.Contains(config.CLIProviders, target.Provider) {
			return true
		}
	}
	return false
}

// Only read-only role callers use this workspace; Theora tools retain Spec.Worktree.
func (e *Engine) prepareCLIWorkDir(ctx context.Context, spec *agent.Spec, id int64, commit, tree string) (func() error, error) {
	noop := func() error { return nil }
	if !cliChain(spec.ProviderName, spec.Fallback) {
		return noop, nil
	}
	path := e.runTemp(id, "cli")
	if path == "" {
		return noop, fmt.Errorf("CLI worktree requires a run id")
	}
	var err error
	if tree != "" {
		commit, err = e.deps.Git.SnapshotCommit(ctx, tree, commit)
	} else if commit == "" {
		return noop, fmt.Errorf("CLI worktree requires an explicit commit")
	}
	if err != nil {
		return noop, err
	}
	if err := e.deps.Git.AddWorktree(ctx, path, "", commit); err != nil {
		// Add may have claimed or registered the tree before checkout failed.
		// Removal checks the existing ownership rather than deleting a directory.
		return noop, errors.Join(err, e.removeGateBase(ctx, path))
	}
	spec.CLIDir = path
	return func() error { return e.removeGateBase(ctx, path) }, nil
}

func (e *Engine) runCLIReadOnly(ctx context.Context, spec agent.Spec, id int64, commit, tree string) (result agent.Result, err error) {
	cleanup, err := e.prepareCLIWorkDir(ctx, &spec, id, commit, tree)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, cleanup()) }()
	return agent.Run(ctx, spec)
}

func adjacentPath(file string) string {
	return path.Clean(strings.ToLower(strings.ReplaceAll(file, `\`, "/")))
}

func adjacentProduction(file string) bool {
	name := adjacentPath(file)
	return !strings.HasSuffix(strings.ReplaceAll(file, `\`, "/"), "/") && !strings.HasSuffix(name, "_test.go") && !strings.HasSuffix(name, "_test.mjs") && !strings.HasSuffix(name, "_test.js")
}

func (e *Engine) gateBaseCommands(ctx context.Context, a *attemptState, opts *gate.Options) ([][]string, string, error) {
	var files []string
	var commands [][]string
	if a.submit == nil {
		return nil, "", nil
	}
	for _, entry := range a.submit.Adjacent {
		if entry.Rule != "2a" {
			continue
		}
		if adjacentProduction(entry.File) {
			files = append(files, entry.File)
		}
		if len(entry.Check) > 0 {
			if err := agent.TaskCommandPolicy(entry.Check); err != nil {
				return nil, "", fmt.Errorf("invalid 2a check: %w", err)
			}
			commands = append(commands, entry.Check, entry.Check)
		}
	}
	if len(commands) == 0 {
		return nil, "", nil
	}
	path := e.runTemp(a.runID, "gate-base")
	if path == "" {
		return nil, "", fmt.Errorf("gate base worktree requires a run id")
	}
	sort.Strings(files)
	commit, err := e.deps.Git.BaseCheckCommit(ctx, a.candidate, a.base, files)
	if err != nil {
		return nil, "", err
	}
	if err := e.deps.Git.AddWorktree(ctx, path, "", commit); err != nil {
		return nil, path, err
	}
	for range len(commands) / 2 {
		opts.CommandOptions = append(opts.CommandOptions,
			gate.CommandOptions{Dir: path, Label: "[base]", ExpectFailure: true, LiteralArgs: true, TaskEnv: true},
			gate.CommandOptions{Label: "[candidate]", LiteralArgs: true, TaskEnv: true})
	}
	return commands, path, nil
}
