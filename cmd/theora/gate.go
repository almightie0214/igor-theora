package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func gateCommand(ctx context.Context, project string, out io.Writer, all ...bool) (int, error) {
	data, err := os.ReadFile(filepath.Join(project, "theora.gate.json"))
	if errors.Is(err, os.ErrNotExist) {
		_, err := fmt.Fprintln(out, lang.Text(lang.Current(), "theora.gate.json 없음: 검사 없음"))
		if err != nil {
			return 1, err
		}
		return 0, nil
	}
	if err != nil {
		return 2, fmt.Errorf("read theora.gate.json: %w", err)
	}
	definition, err := config.ParseGate(data)
	if err != nil {
		return 2, fmt.Errorf("parse theora.gate.json: %w", err)
	}
	// Prepare caches, graph caches and the base checkout live under .theora/, which must stay out of status.
	if len(definition.Prepare) > 0 || len(definition.Tests) > 0 {
		if err := gateExcludeTheora(ctx, project); err != nil {
			return 1, err
		}
	}
	if _, err := fmt.Fprintf(out, "revision: %s\n", gateRevision(ctx, project)); err != nil {
		return 1, err
	}
	report, runErr := runProjectGate(ctx, project, definition, len(all) > 0 && all[0])
	return gateCommandOutput(ctx, project, out, report, runErr)
}

// The prepare links are gone before the caller prints the closing revision.
func runProjectGate(ctx context.Context, project string, definition config.Gate, all bool) (report gate.Report, err error) {
	opts := engine.GateOptions(definition)
	opts.All = all
	opts.PrepareCacheDir = filepath.Join(project, ".theora", "prepare")
	if all {
		if definition.UsesChangedFile() {
			if opts.Changes, err = gateTrackedFiles(ctx, project); err != nil {
				return gate.Report{}, err
			}
		}
	} else if definition.UsesChanges() {
		if opts.Changes, err = gateChangedFiles(ctx, project); err != nil {
			return gate.Report{}, err
		}
	}
	if len(definition.Tests) == 0 {
		return runNativeGate(ctx, project, definition.CommandArgvs(), opts, gate.Run)
	}
	if len(definition.Prepare) > 0 {
		results, cleanup, prepErr := gate.Prepare(ctx, project, opts.Prepare, gate.Options{PrepareCacheDir: opts.PrepareCacheDir})
		defer func() {
			if cleanupErr := cleanup(); cleanupErr != nil {
				err = errors.Join(err, cleanupErr)
				report.Passed = false
			}
		}()
		if prepErr != nil {
			report, err = runNativeGate(ctx, project, nil, gate.Options{Prepared: true, PreparedResults: results}, gate.Run)
			report.Passed = false
			return report, errors.Join(err, prepErr)
		}
		opts.Prepared, opts.PreparedResults = true, results
	}
	changed := make([]string, len(opts.Changes))
	for i, change := range opts.Changes {
		changed[i] = change.Path
	}
	opts.Tests, err = engine.SelectTests(ctx, engine.TestSelection{
		Root: project, CacheDir: filepath.Join(project, ".theora", "codegraph"), Definition: definition, Changes: changed, All: all,
		Prepared: engine.PreparedLinks{CacheDir: opts.PrepareCacheDir, Items: definition.Prepare},
		BaseGraph: func(ctx context.Context) (*codegraph.Graph, error) {
			git, err := openGateGit(ctx, project)
			if err != nil {
				return nil, err
			}
			base, err := gateMergeBase(ctx, git, project)
			if err != nil {
				return nil, err
			}
			return gateBaseGraph(ctx, git, project, base, definition)
		},
	})
	if err != nil {
		return gate.Report{}, err
	}
	return runNativeGate(ctx, project, definition.CommandArgvs(), opts, gate.Run)
}

// gateBaseGraph checks base out under .theora/tmp through core/gitops, whose ownership record lets the removal
// also clear a checkout that failed or was cancelled after the claim. The commit's own prepare step links
// dependencies only while the graph is built, before the checkout is removed.
func gateBaseGraph(ctx context.Context, git gateGit, project, base string, definition config.Gate) (g *codegraph.Graph, err error) {
	path := filepath.Join(project, ".theora", "tmp", fmt.Sprintf("run-%d-gate-base", os.Getpid()))
	defer func() {
		if removeErr := git.repo.RemoveWorktree(context.WithoutCancel(ctx), path, ""); removeErr != nil {
			err = errors.Join(err, removeErr)
		}
	}()
	if err := git.repo.AddWorktree(ctx, path, "", base); err != nil {
		return nil, err
	}
	prepareDir := filepath.Join(project, ".theora", "prepare")
	var prepared engine.PreparedLinks
	if data, readErr := os.ReadFile(filepath.Join(path, "theora.gate.json")); readErr == nil {
		if own, parseErr := config.ParseGate(data); parseErr == nil && len(own.Prepare) > 0 {
			_, cleanup, prepErr := gate.Prepare(ctx, path, engine.GateOptions(own).Prepare, gate.Options{PrepareCacheDir: prepareDir})
			defer func() { err = errors.Join(err, cleanup()) }()
			if prepErr != nil {
				return nil, prepErr
			}
			prepared = engine.PreparedLinks{CacheDir: prepareDir, Items: own.Prepare}
		}
	}
	return engine.BuildGraph(ctx, path, filepath.Join(project, ".theora", "codegraph"), definition, prepared, codegraph.BuildOptions{})
}

// gateGit runs every gate Git command through core/gitops, which disables hooks and fsmonitor.
type gateGit struct {
	repo *gitops.Repo
	dir  string
}

// Engine project root checks do not apply here: a linked worktree still runs its own gate. Like the gate's
// commands, the CLI uses the Git on PATH; without one the project has no repository.
func openGateGit(ctx context.Context, project string) (gateGit, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return gateGit{}, err
	}
	repo, _, failures := gitops.InspectProject(ctx, project)
	if repo == nil {
		return gateGit{}, errors.Join(failures...)
	}
	return gateGit{repo: repo, dir: project}, nil
}

func (g gateGit) output(ctx context.Context, args ...string) (string, error) {
	out, err := g.repo.Local(ctx, g.dir, args...)
	if err != nil {
		return "", fmt.Errorf("gate git: %w", err)
	}
	return out, nil
}

// gateNoRepository reports a missing Git executable or a project outside any repository.
func gateNoRepository(err error) bool {
	return err != nil && (errors.Is(err, exec.ErrNotFound) || strings.Contains(err.Error(), "(cause: not_repository)"))
}

// gateExcludeTheora adds /.theora/ to the repository's info/exclude, never to a tracked .gitignore. The file is
// replaced only with complete contents, so a failed write keeps the existing rules.
func gateExcludeTheora(ctx context.Context, project string) error {
	git, err := openGateGit(ctx, project)
	if gateNoRepository(err) {
		return nil
	}
	if err != nil {
		return err
	}
	out, err := git.output(ctx, "rev-parse", "--git-path", "info/exclude")
	if gateNoRepository(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("locate git exclude: %w", err)
	}
	path := strings.TrimSpace(out)
	if !filepath.IsAbs(path) {
		path = filepath.Join(project, path)
	}
	data, err := fileio.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "/.theora/" {
			return nil
		}
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return fileio.WriteFile(path, append(data, "/.theora/\n"...), 0644)
}

func runNativeGate(ctx context.Context, project string, commands [][]string, opts gate.Options, run func(context.Context, string, [][]string, gate.Options) (gate.Report, error)) (gate.Report, error) {
	return run(ctx, project, commands, opts)
}

func gateCommandOutput(ctx context.Context, project string, out io.Writer, report gate.Report, runErr error) (int, error) {
	if report.Affected != nil {
		if _, err := fmt.Fprintf(out, lang.Text(lang.Current(), "테스트 대상 %d개 패키지\n"), len(report.Affected)); err != nil {
			return 1, errors.Join(runErr, err)
		}
	}
	for _, command := range report.Commands {
		if command.Skipped != "" {
			if _, err := fmt.Fprintf(out, "argv: %q\nskipped: %s\n", command.Argv, command.Skipped); err != nil {
				return 1, errors.Join(runErr, err)
			}
			continue
		}
		_, err := fmt.Fprintf(out, "argv: %q\nexit code: %d\nstdout (truncated=%t):\n%s\nstderr (truncated=%t):\n%s\n", command.Argv, command.ExitCode, command.StdoutTruncated, command.Stdout, command.StderrTruncated, command.Stderr)
		if err != nil {
			return 1, errors.Join(runErr, err)
		}
	}
	if _, err := fmt.Fprintf(out, "revision: %s\n", gateRevision(ctx, project)); err != nil {
		return 1, errors.Join(runErr, err)
	}
	if !report.Passed {
		return 1, runErr
	}
	return 0, nil
}

func gateRevision(ctx context.Context, project string) string {
	git, err := openGateGit(ctx, project)
	if err == nil {
		var head string
		head, err = git.output(ctx, "rev-parse", "HEAD")
		revision := strings.TrimSpace(head)
		if err == nil && len(revision) == 40 {
			status, err := git.output(ctx, "status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none")
			switch {
			case err != nil:
				return "unknown"
			case status != "":
				return revision + " dirty"
			}
			return revision + " clean"
		}
	}
	if gateNoRepository(err) {
		return "none"
	}
	return "unknown"
}

func gateTargetLabel(run store.Run) string {
	if run.Stage != "gate" {
		return ""
	}
	var result struct {
		Affected json.RawMessage `json:"affected"`
	}
	if json.Unmarshal([]byte(run.Result), &result) != nil || len(result.Affected) == 0 || string(result.Affected) == "null" {
		return ""
	}
	var packages []string
	count := 0
	if json.Unmarshal(result.Affected, &packages) == nil {
		count = len(packages)
	} else if json.Unmarshal(result.Affected, &count) != nil {
		return ""
	}
	return fmt.Sprintf(lang.Text(lang.Current(), " · 테스트 대상 %d개 패키지"), count)
}

func gateChangedFiles(ctx context.Context, project string) ([]gate.FileChange, error) {
	git, err := openGateGit(ctx, project)
	if err != nil {
		return nil, err
	}
	base, err := gateMergeBase(ctx, git, project)
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for _, args := range [][]string{
		{"diff", "--name-only", "--no-renames", "-z", base, "HEAD", "--"},
		{"diff", "--name-only", "--no-renames", "-z", "--cached", "HEAD", "--"},
		{"diff", "--name-only", "--no-renames", "-z", "--"},
		{"ls-files", "--others", "--exclude-standard", "-z"},
	} {
		output, err := git.output(ctx, args...)
		if err != nil {
			return nil, err
		}
		for _, file := range strings.Split(output, "\x00") {
			if file != "" && !gateEngineFile(file) {
				files[file] = true
			}
		}
	}
	paths := make([]string, 0, len(files))
	for file := range files {
		paths = append(paths, file)
	}
	sort.Strings(paths)
	changes := make([]gate.FileChange, 0, len(paths))
	for _, file := range paths {
		exists, err := gateWorktreeFileExists(project, file)
		if err != nil {
			return nil, err
		}
		status := "M"
		if !exists {
			status = "D"
		}
		changes = append(changes, gate.FileChange{Status: status, Path: file})
	}
	return changes, nil
}

func gateTrackedFiles(ctx context.Context, project string) ([]gate.FileChange, error) {
	git, err := openGateGit(ctx, project)
	if err != nil {
		return nil, err
	}
	output, err := git.output(ctx, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for _, file := range strings.Split(output, "\x00") {
		if file != "" && !gateEngineFile(file) {
			files[file] = true
		}
	}
	paths := make([]string, 0, len(files))
	for file := range files {
		paths = append(paths, file)
	}
	sort.Strings(paths)
	changes := make([]gate.FileChange, 0, len(paths))
	for _, file := range paths {
		changes = append(changes, gate.FileChange{Status: "M", Path: file})
	}
	return changes, nil
}

// Engine bookkeeping under .theora/ is never a project change.
func gateEngineFile(file string) bool {
	return file == ".theora" || strings.HasPrefix(file, ".theora/")
}

func gateMergeBase(ctx context.Context, git gateGit, project string) (string, error) {
	branch := "main"
	configPath := filepath.Join(project, ".theora", "config", "theora.json")
	if _, err := os.Stat(configPath); err == nil {
		cfg, err := config.Load(configPath)
		if err != nil {
			return "", err
		}
		branch = cfg.Project.Branch
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	upstream, err := git.output(ctx, "rev-parse", "--symbolic-full-name", branch+"@{upstream}")
	if err != nil {
		return "", err
	}
	base, err := git.output(ctx, "merge-base", strings.TrimSpace(upstream), "HEAD")
	return strings.TrimSpace(base), err
}

func gateWorktreeFileExists(dir, name string) (bool, error) {
	if strings.HasSuffix(name, "/") {
		return false, nil
	}
	for {
		part, rest, hasChild := strings.Cut(name, "/")
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !hasChild {
			return !info.IsDir(), nil
		}
		if !info.IsDir() {
			return false, nil
		}
		name = rest
	}
}

func draftGate(project string, out io.Writer) error {
	path := filepath.Join(project, "theora.gate.json")
	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	commands, err := draftCommands(project)
	if err != nil || len(commands) == 0 {
		return err
	}
	gateCommands := make([]config.GateCommand, len(commands))
	for i, argv := range commands {
		gateCommands[i] = config.GateCommand{Argv: argv}
	}
	data, err := json.MarshalIndent(config.Gate{Commands: gateCommands}, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, lang.Text(lang.Current(), "theora.gate.json 초안:\n%s확인 후 커밋하라.\n"), data)
	return err
}

func draftCommands(project string) ([][]string, error) {
	choices := []struct {
		marker   string
		commands [][]string
	}{
		{"go.mod", [][]string{{"go", "build", "./..."}, {"go", "vet", "./..."}, {"go", "test", "./...", "-count=1"}}},
		{"Cargo.toml", [][]string{{"cargo", "build"}, {"cargo", "test"}}},
		{"package.json", [][]string{{"npm", "test"}}},
		{"pyproject.toml", [][]string{{"pytest"}}},
	}
	for _, choice := range choices {
		path := filepath.Join(project, choice.marker)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		if choice.marker == "package.json" {
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			var manifest struct {
				Scripts map[string]json.RawMessage `json:"scripts"`
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return nil, fmt.Errorf("read package.json scripts: %w", err)
			}
			if _, ok := manifest.Scripts["test"]; !ok {
				continue
			}
		}
		return choice.commands, nil
	}
	return nil, nil
}
