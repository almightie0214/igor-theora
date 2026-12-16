package taskloop

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

type Worker = gate.Worker

func (r *run) startWorker(ctx context.Context, dir, cache string, readOnly bool) (Worker, error) {
	return r.workerWithDeny(ctx, dir, cache, filepath.Join(cache, "state"), readOnly, nil)
}

func (r *run) workerWithDeny(ctx context.Context, dir, cache, state string, readOnly bool, deny []string) (Worker, error) {
	policy := sandbox.Policy{AllowWrite: []string{dir, cache}}
	if readOnly {
		policy = sandbox.Policy{AllowWrite: []string{cache}, ReadOnly: []string{dir}}
	}
	if filepath.Dir(state) != cache {
		policy.AllowWrite = append(policy.AllowWrite, state)
	}
	secrets, err := config.SecretsDir(r.opts.Profile)
	if err != nil {
		return nil, err
	}
	policy.DenyRead = append([]string{secrets}, r.task.DenyRead...)
	policy.DenyRead = append(policy.DenyRead, deny...)
	policy.Private = r.private
	policy.Stall = r.opts.stall
	policy.Network = r.decideNetwork
	w, err := r.opts.StartWorker(ctx, r.opts.WorkerExe, dir, policy, sandbox.Env{Home: r.opts.Home, State: state, Cache: cache, Profile: r.opts.Profile})
	if err != nil {
		return nil, err
	}
	return taskWorker{Worker: w, run: r}, nil
}

type taskWorker struct {
	*sandbox.Worker
	run *run
}

func (w taskWorker) Close() error {
	err, release := w.Worker.CloseAndRelease()
	if release != nil {
		err = errors.Join(err, w.run.recordCleanupFailure("샌드박스 권한 회수", release))
	}
	return err
}

func (r *run) recordCleanupFailure(operation string, err error) error {
	r.mu.Lock()
	d := r.newDecision("decision", "harness", operation, operation+" 실패", err.Error())
	r.mu.Unlock()
	r.notifyDecision(d)
	return r.opts.Store.Decision(r.task.ID, store.Decision(d))
}

// An implementer shares the build cache, but each session owns its shell output and MCP logs.
func (r *run) implementerSession(piece string, s session.Session, report *pieceReport, checkpoint store.Checkpoint) (res session.Result, err error) {
	state, err := os.MkdirTemp(filepath.Dir(r.work), "state-")
	if err != nil {
		return res, err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(state)) }()
	return r.runImplementer(r.ctx, piece, s, report, checkpoint, r.work, r.cache, state, nil)
}

func (r *run) runImplementer(ctx context.Context, piece string, s session.Session, report *pieceReport, checkpoint store.Checkpoint, dir, cache, state string, deny []string) (session.Result, error) {
	var w Worker
	s.Tools.OpenExecutor = func() (session.Executor, error) {
		var err error
		w, err = r.workerWithDeny(ctx, dir, cache, state, false, deny)
		return w, err
	}
	res, err := r.session(ctx, piece, s, report, checkpoint)
	if w != nil {
		err = errors.Join(err, w.Close())
	}
	return res, err
}
