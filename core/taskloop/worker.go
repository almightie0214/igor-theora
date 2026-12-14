package taskloop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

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
	if err := r.reportWriteLimits(w, policy.AllowWrite[0]); err != nil {
		return nil, errors.Join(err, w.Close())
	}
	return r.observeWorker(w), nil
}

// The fork reports a restriction only while propagating the grant. Keep
// it for later implementers that share the same work tree.
func (r *run) reportWriteLimits(w *sandbox.Worker, dir string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	warnings, fresh := w.MergeWriteWarnings(r.writeWarnings[dir])
	if len(fresh) > 0 {
		detail := strings.Join(fresh, "\n")
		if err := r.decideLocked("decision", "harness", store.WriteLimitSituation, sandbox.WriteLimit, detail); err != nil {
			return err
		}
		if r.writeWarnings == nil {
			r.writeWarnings = map[string][]string{}
		}
		r.writeWarnings[dir] = warnings
	}
	return nil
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
	r.mu.Lock()
	warnings := r.writeWarnings[r.work]
	r.mu.Unlock()
	if len(warnings) > 0 {
		s.Brief += "\n\n" + sandbox.WriteLimit + " · " + strings.Join(warnings, "\n")
	}
	s.Tools.Executor = w
	return r.session(r.ctx, piece, s, report, checkpoint)
}
