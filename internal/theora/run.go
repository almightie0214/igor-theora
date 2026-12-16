package theora

import (
	"context"
	"os"
	"os/exec"
)

// Wait for the child's registration or stop record. The run stays independent
// of the request and the console after the process is started.
func (a *consoleAPI) startDetached(ctx context.Context, id string) error {
	a.mu.Lock()
	if a.starting[id] {
		a.mu.Unlock()
		return &apiError{409, "Task " + id + " 이미 도는 중"}
	}
	a.starting[id] = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.starting, id)
		a.mu.Unlock()
	}()
	task, err := a.db.TaskRun(id)
	if err != nil {
		return err
	}
	if task == nil {
		return &apiError{404, "없는 Task: " + id}
	}
	if err := task.Finished(id); err != nil {
		return &apiError{409, err.Error()}
	}
	running, err := a.db.Running(id)
	if err != nil {
		return err
	}
	if running {
		return &apiError{409, "Task " + id + " 이미 도는 중"}
	}

	cursor, err := a.db.LastEventID()
	if err != nil {
		return err
	}
	cmd := exec.Command(a.executable, "run", id)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+a.home)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	return a.waitForRun(ctx, id, cursor, exited)
}

func (a *consoleAPI) waitForRun(ctx context.Context, id string, after int64, exited <-chan error) error {
	var exitErr error
	for {
		changed, err := a.subscription()
		if err != nil {
			return err
		}
		status, reason, err := a.db.RunTransition(id, after)
		if err != nil {
			return err
		}
		switch status {
		case "running", "passed":
			return nil
		case "":
			if exited == nil {
				return exitErr
			}
		default:
			if exited != nil {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-exited:
				}
			}
			return &apiError{409, reason}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case exitErr = <-exited:
			exited = nil
		case <-changed:
		}
	}
}
