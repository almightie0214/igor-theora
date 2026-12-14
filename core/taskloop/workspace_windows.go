package taskloop

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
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

func (r *run) forgetWorkspaceGrants(ctx context.Context, workspace string) error {
	dirs := []string{workspace}
	if r.previous != nil {
		dirs = append(dirs, filepath.Join(r.opts.Home, "theora-work", r.previous.Workspace))
	}
	if err := sandbox.ForgetUnder(ctx, r.opts.stall, dirs...); err != nil {
		return errors.Join(err, r.recordCleanupFailure("srt 기록 정리", err))
	}
	return nil
}

func (w taskWorker) record(line string) {
	w.run.commandsMu.Lock()
	defer w.run.commandsMu.Unlock()
	w.run.commands = append(w.run.commands, line)
}

func (w taskWorker) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, bool, error) {
	w.record(c.Line)
	return w.Worker.Run(ctx, c)
}

func (w taskWorker) StartBackground(c sandbox.Command, started func(uint64)) (uint64, string, error) {
	w.record(c.Line)
	return w.Worker.StartBackground(c, started)
}
