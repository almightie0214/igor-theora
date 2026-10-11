package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

func gateCommand(ctx context.Context, project string, out io.Writer, all ...bool) (int, error) {
	data, err := os.ReadFile(filepath.Join(project, "theora.gate.json"))
	if err != nil {
		return 2, fmt.Errorf("read theora.gate.json: %w", err)
	}
	definition, err := config.ParseGate(data)
	if err != nil {
		return 2, fmt.Errorf("parse theora.gate.json: %w", err)
	}
	opts := gate.Options{Timeout: time.Duration(definition.Timeout), Affected: definition.Affected, All: len(all) > 0 && all[0]}
	if definition.UsesAffected() && !opts.All {
		opts.ChangedFiles, err = gateChangedFiles(ctx, project)
		if err != nil {
			return 1, err
		}
	}
	report, runErr := gate.Run(ctx, project, definition.Commands, opts)
	if report.Affected != nil {
		if _, err := fmt.Fprintf(out, "테스트 대상 %d개 패키지\n", len(report.Affected)); err != nil {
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
	if !report.Passed {
		return 1, runErr
	}
	return 0, nil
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
	return fmt.Sprintf(" · 테스트 대상 %d개 패키지", count)
}

func gateChangedFiles(ctx context.Context, project string) ([]string, error) {
	branch := "main"
	configPath := filepath.Join(project, ".theora", "config", "theora.json")
	if _, err := os.Stat(configPath); err == nil {
		cfg, err := config.Load(configPath)
		if err != nil {
			return nil, err
		}
		branch = cfg.Project.Branch
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	upstream, err := gateGit(ctx, project, "rev-parse", "--symbolic-full-name", branch+"@{upstream}")
	if err != nil {
		return nil, err
	}
	base, err := gateGit(ctx, project, "merge-base", strings.TrimSpace(upstream), "HEAD")
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for _, args := range [][]string{
		{"diff", "--name-only", "--no-renames", "-z", strings.TrimSpace(base), "HEAD", "--"},
		{"diff", "--name-only", "--no-renames", "-z", "--cached", "HEAD", "--"},
		{"diff", "--name-only", "--no-renames", "-z", "--"},
		{"ls-files", "--others", "--exclude-standard", "-z"},
	} {
		output, err := gateGit(ctx, project, args...)
		if err != nil {
			return nil, err
		}
		for _, file := range strings.Split(output, "\x00") {
			if file != "" {
				files[file] = true
			}
		}
	}
	paths := make([]string, 0, len(files))
	for file := range files {
		paths = append(paths, file)
	}
	sort.Strings(paths)
	return paths, nil
}

func gateGit(ctx context.Context, project string, args ...string) (string, error) {
	result, err := gate.RunCommand(ctx, project, append([]string{"git"}, args...), gate.Options{})
	if err != nil {
		return "", fmt.Errorf("gate changed paths: %w: %s", err, result.Stderr)
	}
	if result.StdoutTruncated {
		return "", fmt.Errorf("gate changed paths: git output truncated")
	}
	return string(result.Stdout), nil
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
	data, err := json.MarshalIndent(config.Gate{Commands: commands, Timeout: config.Duration(30 * time.Minute)}, "", "  ")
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
	_, err = fmt.Fprintf(out, "theora.gate.json 초안:\n%s확인 후 커밋하라.\n", data)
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
