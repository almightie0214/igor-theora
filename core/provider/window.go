package provider

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type catalog struct {
	mu      sync.Mutex
	windows map[string]int
}

func (r *Role) Window(ctx context.Context, provider, model string) (int, error) {
	_, size, err := r.window(ctx, provider, model, false)
	return size, err
}

func (r *Role) RefreshWindow(ctx context.Context, provider, model string) (int, int, error) {
	return r.window(ctx, provider, model, true)
}

func (r *Role) window(ctx context.Context, provider, model string, refresh bool) (int, int, error) {
	if providerPresets[provider] == nil {
		return 0, 0, fmt.Errorf("unknown provider %q", provider)
	}
	value, _ := r.accounts.catalogs.LoadOrStore(provider, &catalog{})
	c := value.(*catalog)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	if c.windows[model] == 0 {
		saved, err := r.accounts.states.LoadModels(ctx, provider)
		if err != nil {
			return 0, 0, err
		}
		c.windows = saved
		if c.windows == nil {
			c.windows = make(map[string]int)
		}
	}
	old := c.windows[model]
	if old > 0 && !refresh {
		return old, old, nil
	}
	fresh, err := r.accounts.fetchWindows(ctx, config.Target{Provider: provider, Model: model})
	if fresh[model] <= 0 {
		return old, 0, errors.Join(fmt.Errorf("no context window for %s/%s", provider, model), err)
	}
	// Keep previously known sizes until that particular model is refreshed.
	for name := range fresh {
		if name != model && (refresh || c.windows[name] > 0) {
			delete(fresh, name)
		}
	}
	if err := r.accounts.states.SaveModels(ctx, provider, fresh, time.Now()); err != nil {
		return old, 0, err
	}
	maps.Copy(c.windows, fresh)
	return old, fresh[model], nil
}

func (pool *accounts) fetchWindows(ctx context.Context, t config.Target) (map[string]int, error) {
	order, err := readOrder(pool.dir)
	if err != nil {
		return nil, err
	}
	files, _, err := accountFiles(pool.dir, t.Provider, order)
	if err != nil {
		return nil, err
	}
	windows := make(map[string]int)
	var last error
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a := pool.get(t.Provider, f.key)
		client, err := a.available(t, f, pool.http)
		if err == nil {
			var listed map[string]int
			listed, err = client.ModelWindows(ctx, t.Model)
			maps.Copy(windows, listed)
			if windows[t.Model] > 0 {
				return windows, nil
			}
			if _, query := a.outcome(t.Model, codex.Response{}, err); query {
				a.recheck(ctx, client)
			}
		}
		if err != nil {
			last = err
		}
	}
	return windows, last
}
