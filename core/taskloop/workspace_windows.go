package taskloop

import (
	"context"
	"errors"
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

func (r *run) driveWorkspace(workspace string) (string, error) {
	r.stopDefender = r.watchDefender(workspace)
	return r.drive()
}

func (r *run) cleanupWorkspace(ctx context.Context, workspace string) error {
	if r.stopDefender != nil {
		r.stopDefender()
	}
	return errors.Join(r.forgetWorkspaceGrants(ctx, workspace), fileio.RemoveAll(workspace))
}

func (r *run) observeWorker(w Worker) Worker {
	return commandWorker{Worker: w, run: r}
}

func (r *run) forgetWorkspaceGrants(ctx context.Context, workspace string) error {
	dirs := []string{workspace}
	if r.previous != nil {
		dirs = append(dirs, filepath.Join(r.opts.Home, "theora-work", r.previous.Workspace))
	}
	if err := sandbox.ForgetUnder(ctx, r.opts.stall, dirs...); err != nil {
		d := r.newDecision("decision", "harness", "srt 기록 정리", "srt 기록 정리 실패", err.Error())
		r.notifyDecision(d)
		return errors.Join(err, r.opts.Store.Decision(r.task.ID, store.Decision(d)))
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

func (w commandWorker) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, bool, error) {
	w.record(c.Line)
	return w.Worker.Run(ctx, c)
}

func (w commandWorker) StartBackground(c sandbox.Command, started func(uint64)) (uint64, string, error) {
	w.record(c.Line)
	return w.Worker.StartBackground(c, started)
}
