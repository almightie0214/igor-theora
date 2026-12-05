package goalloop

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/implement"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Worker interface {
	implement.Executor
	Close() error
}

type executor struct {
	Worker
	defaults map[string]string
}

func (e executor) Run(command, dir string, env map[string]string, timeout time.Duration) (sandbox.Result, error) {
	merged := maps.Clone(e.defaults)
	for key, value := range env {
		// The Windows environment is case-insensitive.
		merged[strings.ToUpper(key)] = value
	}
	return e.Worker.Run(command, dir, merged, timeout)
}

func shellDefaults(work, cache string) map[string]string {
	return map[string]string{
		"GOCACHE": filepath.Join(cache, "go-build"), "GOMODCACHE": filepath.Join(cache, "go-mod"),
		"NPM_CONFIG_CACHE": filepath.Join(cache, "npm"), "GOTMPDIR": cache, "TEMP": cache, "TMP": cache,
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "safe.directory", "GIT_CONFIG_VALUE_0": filepath.ToSlash(work),
	}
}

func (r *run) startWorker(ctx context.Context, cache string, policy sandbox.Policy) (executor, error) {
	policy.DenyRead = []string{filepath.Join(r.opts.Home, "secrets")}
	policy.AllowedDomains = r.goal.Network
	w, err := r.opts.StartWorker(ctx, r.opts.WorkerExe, r.work, policy)
	return executor{Worker: w, defaults: shellDefaults(r.work, cache)}, err
}

type reviewerTools struct{ executor }

var errReadOnly = errors.New("review is read-only")

func (reviewerTools) WriteFile(string, []byte) error    { return errReadOnly }
func (reviewerTools) Edit(string, string, string) error { return errReadOnly }
