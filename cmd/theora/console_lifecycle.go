package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/lang"
)

func (c *consoleControl) lifecycle(ctx context.Context, path string, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	if path == "/engine/start" {
		return c.startExecutionEngine(ctx, target)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if path == "/ui/stop" {
		return consoleRow{}, 200, nil
	}
	if path == "/ui/restart" {
		next, err := nextChildBinary(c.home)
		if err != nil || next == "" {
			next, err = c.executable()
		}
		return consoleRow{"next": next}, statusForError(err), err
	}
	state, err := c.engineState(ctx, target.Path)
	if err != nil {
		return nil, 500, err
	}
	running := state["state"] == "running"
	switch path {
	case "/engine/stop", "/quota/refresh", "/engine/reload":
		if !running {
			return nil, 409, errors.New(lang.Text(language, "엔진이 꺼져 있다"))
		}
		name := "stop"
		if path == "/quota/refresh" {
			name = "quota"
		} else if path == "/engine/reload" {
			name = "reload"
		}
		if err := writeRuntimeSignal(target.Path, name); err != nil {
			return nil, 500, err
		}
		c.wakeEngine(target.Path, target.Wake)
		return consoleRow{}, 200, nil
	case "/ui/update":
		if !c.uiUpdate.ready(state, c.now()) {
			return nil, 409, errors.New(lang.Text(language, "새 UI 버전이 없다"))
		}
		next, err := nextChildBinary(c.home)
		return consoleRow{"next": next}, statusForError(err), err
	}
	return nil, 404, errors.New("not found")
}

// The cold parent owns activation and reset, so it must acquire its own control lock.
func (c *consoleControl) startExecutionEngine(ctx context.Context, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	c.mu.Lock()
	defer c.mu.Unlock()
	parent, err := consoleExecutionParent(target.Path)
	if err != nil {
		return nil, 500, err
	}
	if parent.PID > 0 && processAlive(parent.PID) || c.executionProcess(target.Path) != nil {
		return nil, 409, errors.New(lang.Text(language, "엔진이 이미 실행 중이다"))
	}
	control, err := target.Store.ExecutionControl(ctx)
	if err != nil {
		return nil, 500, err
	}
	if _, err := c.executionEngine(ctx, target.Path, target.Store, control.Generation); err != nil {
		return nil, 500, err
	}
	return consoleRow{}, 200, nil
}

func startConsoleProcess(binary, command, project, logName string) (int, func() error, error) {
	return startConsoleCommand(binary, []string{command}, project, logName)
}

// Ordinary os/exec keeps the console process group; UI exit does not cancel the run.
func startConsoleCommand(binary string, args []string, project, logName string) (int, func() error, error) {
	path := runtimePath(project, logName)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return 0, nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return 0, nil, err
	}
	cmd := exec.Command(binary, append(append([]string{}, args...), "--project", project)...)
	cmd.Stdout, cmd.Stderr = file, file
	if err := cmd.Start(); err != nil {
		file.Close()
		return 0, nil, err
	}
	return cmd.Process.Pid, func() error {
		err := cmd.Wait()
		code := -1
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		slog.New(slog.NewJSONHandler(file, nil)).Info("console process exited", "command", args[0], "exit", code, "error", err)
		return errors.Join(err, file.Close())
	}, nil
}
