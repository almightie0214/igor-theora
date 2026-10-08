package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
)

func (c *consoleControl) lifecycle(ctx context.Context, path string) (consoleRow, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if path == "/ui/stop" {
		return consoleRow{}, 200, nil
	}
	state, err := consoleEngine(ctx, c.project)
	if err != nil {
		return nil, 500, err
	}
	running := state["state"] == "running" || c.enginePID > 0 && processAlive(c.enginePID)
	switch path {
	case "/engine/start":
		if running {
			return nil, 409, errors.New("엔진이 실행 중이다")
		}
		return c.startEngine()
	case "/engine/stop", "/quota/refresh":
		if !running {
			return nil, 409, errors.New("엔진이 꺼져 있다")
		}
		name := "stop"
		if path == "/quota/refresh" {
			name = "quota"
		}
		if err := writeRuntimeSignal(c.project, name); err != nil {
			return nil, 500, err
		}
		connectWake(c.wake)
		return consoleRow{}, 200, nil
	case "/ui/restart":
		if state["next_ready"] != true {
			return nil, 409, errors.New("새 UI 버전이 없다")
		}
		next, err := nextChildBinary(c.project, nil)
		return consoleRow{"next": next}, statusForError(err), err
	}
	return nil, 404, errors.New("not found")
}

func (c *consoleControl) startEngine() (consoleRow, int, error) {
	binary, err := c.executable()
	if err != nil {
		return nil, 500, err
	}
	pid, wait, err := c.start(binary, "run", c.project, "run.log")
	if err != nil {
		return nil, 500, err
	}
	c.enginePID = pid
	go func() {
		_ = wait()
		c.mu.Lock()
		if c.enginePID == pid {
			c.enginePID = 0
		}
		c.mu.Unlock()
		c.signals.publish(1)
	}()
	return consoleRow{}, 200, nil
}

// Ordinary os/exec keeps the console process group; UI exit does not cancel run.
func startConsoleProcess(binary, command, project, logName string) (int, func() error, error) {
	path := runtimePath(project, logName)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return 0, nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return 0, nil, err
	}
	cmd := exec.Command(binary, command, "--project", project)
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
		slog.New(slog.NewJSONHandler(file, nil)).Info("console process exited", "command", command, "exit", code, "error", err)
		return errors.Join(err, file.Close())
	}, nil
}
