package taskloop

import (
	"context"
	"errors"
	"fmt"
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
	policy.Warn = func(line string) { fmt.Fprintln(r.opts.Progress, line) }
	w, err := r.opts.StartWorker(ctx, r.opts.WorkerExe, dir, policy, sandbox.Env{Home: r.opts.Home, State: state, Cache: cache, Profile: r.opts.Profile})
	if err != nil {
		return nil, err
	}
	return r.observeWorker(w), nil
}

// An implementer shares the build cache, but each session owns its shell output and MCP logs.
func (r *run) implementerSession(piece string, s session.Session, report *pieceReport, checkpoint store.Checkpoint) (res session.Result, err error) {
	state, err := os.MkdirTemp(filepath.Dir(r.work), "state-")
	if err != nil {
		return res, err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(state)) }()
	w, err := r.workerWithDeny(r.ctx, r.work, r.cache, state, false, nil)
	if err != nil {
		return res, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	s.Tools.Executor = w
	return r.session(r.ctx, piece, s, report, checkpoint)
}
