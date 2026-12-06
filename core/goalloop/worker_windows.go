package goalloop

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/implement"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Worker interface {
	implement.Executor
	Close() error
}

func (r *run) startWorker(ctx context.Context, cache string, policy sandbox.Policy) (Worker, error) {
	state, err := os.MkdirTemp(filepath.Dir(r.work), "state-")
	if err != nil {
		return nil, err
	}
	policy.AllowWrite = append(policy.AllowWrite, state)
	secrets, err := config.SecretsDir()
	if err != nil {
		return nil, err
	}
	policy.DenyRead = append(policy.DenyRead, secrets)
	policy.Private = r.private
	return r.opts.StartWorker(ctx, r.opts.WorkerExe, r.work, policy, sandbox.Env{State: state, Cache: cache})
}

type reviewerTools struct{ Worker }

var errReadOnly = errors.New("review is read-only")

func (reviewerTools) WriteFile(string, []byte) error    { return errReadOnly }
func (reviewerTools) Edit(string, string, string) error { return errReadOnly }
