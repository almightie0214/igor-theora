package taskloop

import (
	"context"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Worker = gate.Worker

func (r *run) startWorker(ctx context.Context, dir, cache string, readOnly bool) (Worker, error) {
	return r.workerWithDeny(ctx, dir, cache, readOnly, nil)
}

func (r *run) workerWithDeny(ctx context.Context, dir, cache string, readOnly bool, deny []string) (Worker, error) {
	policy := sandbox.Policy{AllowWrite: []string{dir, cache}}
	if readOnly {
		policy = sandbox.Policy{AllowWrite: []string{cache}, ReadOnly: []string{dir}}
	}
	// Disposable workers keep their entire profile inside their own cache.
	state := filepath.Join(cache, "state")
	if cache == r.cache {
		var err error
		state, err = os.MkdirTemp(filepath.Dir(r.work), "state-")
		if err != nil {
			return nil, err
		}
		policy.AllowWrite = append(policy.AllowWrite, state)
	}
	secrets, err := config.SecretsDir()
	if err != nil {
		return nil, err
	}
	policy.DenyRead = append([]string{secrets}, r.task.DenyRead...)
	policy.DenyRead = append(policy.DenyRead, deny...)
	policy.Private = r.private
	w, err := r.opts.StartWorker(ctx, r.opts.WorkerExe, dir, policy, sandbox.Env{State: state, Cache: cache})
	if err != nil {
		return nil, err
	}
	return commandWorker{Worker: w, run: r}, nil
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
