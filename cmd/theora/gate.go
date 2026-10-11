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
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
)

func gateCommand(ctx context.Context, project string, out io.Writer) (int, error) {
	data, err := os.ReadFile(filepath.Join(project, "theora.gate.json"))
	if err != nil {
		return 2, fmt.Errorf("read theora.gate.json: %w", err)
	}
	definition, err := config.ParseGate(data)
	if err != nil {
		return 2, fmt.Errorf("parse theora.gate.json: %w", err)
	}
	if _, err := fmt.Fprintf(out, "revision: %s\n", gateRevision(ctx, project)); err != nil {
		return 1, err
	}
	report, runErr := gate.Run(ctx, project, definition.Commands, gate.Options{Timeout: time.Duration(definition.Timeout)})
	for _, command := range report.Commands {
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
	// RunCommand excludes Git overrides and locale variables from the environment.
	head, err := gate.RunCommand(ctx, project, []string{"git", "rev-parse", "HEAD"}, gate.Options{})
	if errors.Is(err, exec.ErrNotFound) || (err != nil && strings.Contains(string(head.Stderr), "fatal: not a git repository")) {
		return "none"
	}
	revision := strings.TrimSpace(string(head.Stdout))
	if err != nil || head.StdoutTruncated || len(revision) != 40 {
		return "unknown"
	}
	status, err := gate.RunCommand(ctx, project, []string{"git", "status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none"}, gate.Options{})
	if err != nil {
		return "unknown"
	}
	if len(status.Stdout) != 0 {
		return revision + " dirty"
	}
	return revision + " clean"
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
