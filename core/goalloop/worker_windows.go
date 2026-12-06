package goalloop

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
	policy.DenyRead = append([]string{secrets}, r.goal.DenyRead...)
	policy.Private = r.private
	return r.opts.StartWorker(ctx, r.opts.WorkerExe, dir, policy, sandbox.Env{State: state, Cache: cache})
}
