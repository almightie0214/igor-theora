package taskloop

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

type Worker = gate.Worker

// A worker that never started is a harness failure, including when the
// tool runs in an asynchronous piece. Stop the owner before another call.
func (r *run) startFailure(ctx context.Context, cause error) error {
	if ctx.Err() != nil {
		return cause
	}
	err := fmt.Errorf("%w: %w", session.ErrSandboxStart, cause)
	r.abort(err)
	return err
}

func (r *run) startWorker(ctx context.Context, dir string, readOnly bool) (Worker, string, error) {
	cache, err := os.MkdirTemp(filepath.Dir(r.work), "cache-")
	if err != nil {
		return nil, "", r.startFailure(ctx, err)
	}
	w, err := r.workerWithDeny(ctx, dir, cache, filepath.Join(cache, "state"), readOnly, nil)
	if err != nil {
		return nil, "", errors.Join(err, fileio.RemoveAll(cache))
	}
	return w, cache, nil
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
		return nil, r.startFailure(ctx, err)
	}
	policy.DenyRead = append([]string{secrets}, r.task.DenyRead...)
	policy.DenyRead = append(policy.DenyRead, deny...)
	policy.Private = r.private
	policy.Stall = r.opts.stall
	policy.Network = r.decideNetwork
	env := sandbox.Env{Home: r.opts.Home, State: state, Cache: cache, Profile: r.opts.Profile}
	start := r.opts.StartWorker
	if start == nil {
		start = sandbox.Start
		// Only srt uses private temp folders. Their presence requires grant recovery.
		if runtime.GOOS == "windows" {
			env.Temp = filepath.Join(filepath.Dir(r.work), "temp-"+rand.Text())
			if err := os.Mkdir(env.Temp, 0700); err != nil {
				return nil, r.startFailure(ctx, err)
			}
		}
	}
	w, err := start(ctx, r.opts.WorkerExe, dir, policy, env)
	if err != nil {
		return nil, r.startFailure(ctx, err)
	}
	return taskWorker{Worker: w, run: r}, nil
}

type taskWorker struct {
	*sandbox.Worker
	run *run
}

func (w taskWorker) WriteFile(path string, data []byte) error {
	return w.run.store.UpdateFile(func() error { return w.Worker.WriteFile(path, data) })
}

func (w taskWorker) EditMany(path string, edits []sandbox.Edit) error {
	return w.run.store.UpdateFile(func() error { return w.Worker.EditMany(path, edits) })
}

func (w taskWorker) Close() error {
	err, release := w.Worker.CloseAndRelease()
	if release != nil {
		err = errors.Join(err, w.run.recordCleanupFailure(lang.Say("샌드박스 권한 회수"), release))
	}
	return err
}

func (r *run) recordCleanupFailure(operation string, err error) error {
	r.mu.Lock()
	d := r.newDecision("decision", "harness", operation, lang.Say("%s 실패", operation), err.Error())
	r.mu.Unlock()
	r.notifyDecision(d)
	return r.opts.Store.Decision(r.task.ID, store.Decision(d))
}

// An implementer shares the build cache, but each session owns its shell output and MCP logs.
func (r *run) implementerSession(ctx context.Context, piece string, s session.Session, report *pieceReport, checkpoint store.Checkpoint) (res session.Result, err error) {
	state, err := os.MkdirTemp(filepath.Dir(r.work), "state-")
	if err != nil {
		return res, r.startFailure(ctx, err)
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(state)) }()
	w, err := r.workerWithDeny(ctx, r.work, r.cache, state, false, nil)
	if err != nil {
		return res, err
	}
	return r.runImplementer(ctx, piece, s, report, checkpoint, w)
}

func (r *run) runImplementer(ctx context.Context, piece string, s session.Session, report *pieceReport, checkpoint store.Checkpoint, w Worker) (res session.Result, err error) {
	defer func() { err = errors.Join(err, w.Close()) }()
	s.Tools.OpenExecutor = func() (session.Executor, error) { return w, nil }
	return r.session(ctx, piece, s, report, checkpoint)
}
