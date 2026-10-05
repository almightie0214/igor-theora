package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// observedProvider updates admission immediately, even while another task is
// still executing. Successful responses reset consecutive outage backoff.
type observedProvider struct {
	engine *Engine
	task   string
	run    int64
	stage  string
}

func (p observedProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	resp, err := p.engine.deps.Provider.Complete(ctx, req)
	p.engine.providerMu.Lock()
	defer p.engine.providerMu.Unlock()
	e := p.engine
	if err == nil && resp.Status == "completed" {
		e.backoff = 0
		e.startAfter = time.Time{}
	}
	if errors.Is(err, codex.ErrProviderUnavailable) {
		e.backoff = min(e.backoff*2, e.deps.Limits.ProviderBackoffMax)
		if e.backoff == 0 {
			e.backoff = e.deps.Limits.ProviderBackoffInitial
		}
		e.startAfter = e.deps.Clock.Now().Add(e.backoff)
	}
	var rejected *codex.ErrProviderRejected
	if errors.As(err, &rejected) {
		e.pauseAuth(p.task, p.run, p.stage, err)
	} else if resp.Status == "failed" {
		e.pauseAuth(p.task, p.run, p.stage, errors.New(resp.Error))
	}
	return resp, err
}

func (e *Engine) pauseAuth(task string, run int64, stage string, cause error) {
	if e.authPaused {
		return
	}
	e.authPaused = true
	e.authStamp = e.authTime()
	e.deps.Logger.Warn("provider rejected; fix auth (theora login) or roles model, then restart theora run", "task", task, "run", run, "stage", stage, "error", cause.Error())
}

func (e *Engine) authTime() time.Time {
	var latest time.Time
	for _, name := range []string{"codex-auth.json", "claude-auth.json", "xai-auth.json"} {
		info, err := os.Stat(filepath.Join(e.deps.ProjectPath, ".theora", "config", name))
		if err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	return latest
}

func (e *Engine) canStart() bool {
	e.providerMu.Lock()
	defer e.providerMu.Unlock()
	if e.authPaused {
		stamp := e.authTime()
		if stamp.IsZero() || stamp.Equal(e.authStamp) {
			return false
		}
		e.authPaused = false
	}
	return !e.deps.Clock.Now().Before(e.startAfter)
}
