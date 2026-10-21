package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/store"
)

func (c *consoleControl) lifecycle(ctx context.Context, path string, target consoleTarget) (consoleRow, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if path == "/ui/stop" {
		return consoleRow{}, 200, nil
	}
	if path == "/ui/restart" {
		next, err := nextChildBinary(c.home, nil)
		if err != nil || next == "" {
			next, err = c.executable()
		}
		return consoleRow{"next": next}, statusForError(err), err
	}
	state, err := c.engineState(ctx, target.Path)
	if err != nil {
		return nil, 500, err
	}
	running := state["state"] == "running" || c.enginePID > 0 && processAlive(c.enginePID)
	switch path {
	case "/engine/stop", "/quota/refresh", "/engine/reload":
		if !running {
			return nil, 409, errors.New("엔진이 꺼져 있다")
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
			return nil, 409, errors.New("새 UI 버전이 없다")
		}
		next, err := nextChildBinary(c.home, nil)
		return consoleRow{"next": next}, statusForError(err), err
	}
	return nil, 404, errors.New("not found")
}

// Contract 1 starts a cold parent without selecting work. Do not take the
// contract-0 file lock: the new parent needs it while initializing.
func (c *consoleControl) startExecutionEngine(ctx context.Context, target consoleTarget) (consoleRow, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	parent, err := consoleExecutionParent(target.Path)
	if err != nil {
		return nil, 500, err
	}
	if parent.PID > 0 && processAlive(parent.PID) || c.executionProcess(target.Path) != nil {
		return nil, 409, errors.New("엔진이 이미 실행 중이다")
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

type consoleRunInput struct {
	Action string `json:"action"`
	Target string `json:"target"`
}

func consoleControlInput(data []byte) (consoleRunInput, error) {
	var input consoleRunInput
	if err := decodeConsole(data, &input); err != nil {
		return input, err
	}
	if input.Action != "start" && input.Action != "until" && input.Action != "stop" && input.Action != "halt" {
		return input, errors.New("unknown run control action")
	}
	if input.Action == "until" && !controlTarget(input.Target) || input.Action != "until" && input.Target != "" {
		return input, errors.New("invalid run control target")
	}
	return input, nil
}

func (c *consoleControl) runControl(ctx context.Context, data []byte, target consoleTarget) (row consoleRow, code int, err error) {
	control, err := target.Store.ExecutionControl(ctx)
	if err != nil {
		return nil, 500, err
	}
	if control.Contract == 1 {
		return nil, 409, errors.New("execution contract 1 requires /execution; old run control is disabled")
	}
	input, err := consoleControlInput(data)
	if err != nil {
		return nil, 400, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	lock, err := lockExecutionControl(ctx, target.Path)
	if err != nil {
		code = 500
		if errors.Is(err, context.DeadlineExceeded) {
			code = 409
		}
		return nil, code, err
	}
	defer func() {
		if failure := closeExecutionControl(lock); failure != nil {
			code, err = 500, errors.Join(err, failure)
		}
	}()
	control, err = target.Store.ExecutionControl(ctx)
	if err != nil {
		return nil, 500, err
	}
	if control.Contract == 1 {
		return nil, 409, errors.New("execution contract 1 requires /execution; old run control is disabled")
	}
	if uiRunState(target.Path) != "stopped" {
		result, err := applyRunControl(ctx, target.Store, target.Path, target.Wake, input.Action, input.Target)
		return consoleRow{"control": result.Control, "child": result.Child}, consoleControlCode(err), err
	}
	return c.startRunControl(ctx, input, target)
}

// The caller owns both the console mutex and the contract lock through launch.
func (c *consoleControl) startRunControl(ctx context.Context, input consoleRunInput, target consoleTarget) (consoleRow, int, error) {
	state, err := consoleEngine(ctx, target.Path)
	if err != nil {
		return nil, 500, err
	}
	if state["state"] == "running" || c.enginePID > 0 && processAlive(c.enginePID) || input.Action == "stop" || input.Action == "halt" {
		return nil, 409, errors.New("엔진이 꺼져 있다")
	}
	ctl := store.RunControl{Mode: store.ControlRunning}
	if input.Action == "until" {
		ctl.Mode, ctl.Target = store.ControlUntil, input.Target
	}
	if _, err := target.Store.SetRunControl(ctx, ctl, nil); err != nil {
		return nil, consoleControlCode(err), err
	}
	if _, code, err := c.startEngine(input, target.Path); err != nil {
		return nil, code, err
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"control": ctl, "child": 0}, 200, nil
}

func consoleControlCode(err error) int {
	switch {
	case err == nil:
		return 200
	case errors.Is(err, store.ErrControlTargetUnknown):
		return 400
	case errors.Is(err, store.ErrControlTargetDone):
		return 409
	case err.Error() == "엔진이 꺼져 있다" || err.Error() == "실행 상태가 바뀌었습니다. 다시 요청하세요":
		return 409
	default:
		return 500
	}
}

func (c *consoleControl) startEngine(input consoleRunInput, project string) (consoleRow, int, error) {
	binary, err := c.executable()
	if err != nil {
		return nil, 500, err
	}
	args := []string{"run", "--start"}
	if input.Action == "until" {
		args = []string{"run", "--until", input.Target}
	}
	pid, wait, err := c.start(binary, args, project, "run.log")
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
		c.signals.change(project, []string{"run.state"})
	}()
	return consoleRow{}, 200, nil
}

// Ordinary os/exec keeps the console process group; UI exit does not cancel run.
func startConsoleProcess(binary, command, project, logName string) (int, func() error, error) {
	return startConsoleCommand(binary, []string{command}, project, logName)
}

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
