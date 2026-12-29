package taskloop

import (
	"context"
	"errors"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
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
	err := sandbox.ForgetUnder(ctx, r.opts.stall, workspace)
	if err != nil {
		err = errors.Join(err, r.recordCleanupFailure(lang.Say("srt 기록 정리"), err))
	}
	return errors.Join(err, removeWorkspace(workspace, err))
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
