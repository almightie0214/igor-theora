package taskloop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

type workspaceState struct {
	stopDefender func()
	commandsMu   sync.Mutex
	commands     []string
}

func createWorkspaceDirectory(dir string, parent bool) error {
	// Git needs ancestor attributes, and tasks must be able to create their workspace.
	if parent {
		return fileio.CreateDirectory(dir, "(A;;0x84;;;AU)")
	}
	return fileio.CreateDirectory(dir, "(A;;0x80;;;AU)")
}

func (r *run) driveWorkspace(workspace string) (string, error) {
	r.stopDefender = r.watchDefender(workspace)
	return r.drive()
}

func (r *run) cleanupWorkspace(ctx context.Context, workspace string) error {
	if r.stopDefender != nil {
		r.stopDefender()
	}
	return errors.Join(r.forgetWorkspaceGrants(ctx, workspace), os.RemoveAll(workspace))
}

func (r *run) observeWorker(w Worker) Worker {
	return commandWorker{Worker: w, run: r}
}

func (r *run) forgetWorkspaceGrants(ctx context.Context, workspace string) error {
	dirs := []string{workspace}
	if r.previous != nil {
		dirs = append(dirs, filepath.Join(r.opts.Home, "theora-work", r.previous.Workspace))
	}
	if err := sandbox.ForgetUnder(ctx, dirs...); err != nil {
		d := r.newDecision("decision", "harness", "srt 기록 정리", "srt 기록 정리 실패", err.Error())
		r.notifyDecision(d)
		if recordErr := r.opts.Store.Decision(r.task.ID, store.Decision(d)); recordErr != nil {
			return errors.Join(err, recordErr)
		}
	}
	return nil
}

type commandWorker struct {
	Worker
	run *run
}

func (w commandWorker) record(line string) {
	w.run.commandsMu.Lock()
	defer w.run.commandsMu.Unlock()
	w.run.commands = append(w.run.commands, line)
}

func (w commandWorker) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, error) {
	w.record(c.Line)
	return w.Worker.Run(ctx, c)
}

func (w commandWorker) Background(c sandbox.Command) (uint64, error) {
	w.record(c.Line)
	return w.Worker.Background(c)
}
