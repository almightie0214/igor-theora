package theora

import (
	"context"
	"errors"
	"os"
	"os/exec"

	"github.com/almightie0214/igor-theora/core/store"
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

	return a.launchRun(ctx, id)
}

func (a *consoleAPI) launchRun(ctx context.Context, id string) error {
	cursor, err := a.db.LastEventID()
	if err != nil {
		return err
	}
	leave, err := a.db.ReserveRun()
	if errors.Is(err, store.ErrStopping) {
		return &apiError{409, err.Error()}
	}
	if err != nil {
		return err
	}
	if err := a.ctx.Err(); err != nil {
		return errors.Join(err, leave())
	}
	cmd := exec.Command(a.executable, "run", id)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+a.home)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return errors.Join(err, leave())
	}
	exited := make(chan error, 1)
	// A canceled HTTP request does not imply that its child has started.
	go func() { exited <- errors.Join(cmd.Wait(), leave()) }()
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
