package provider

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type catalog struct {
	mu     sync.Mutex
	models map[string]codex.Model
}

func (r *Role) Window(ctx context.Context, provider, model string) (int, error) {
	_, info, err := r.modelInfo(ctx, provider, model, false, 0)
	return info.Window, err
}

func (r *Role) RefreshWindow(ctx context.Context, provider, model string) (int, int, error) {
	old, info, err := r.modelInfo(ctx, provider, model, true, 0)
	return old, info.Window, err
}

func (r *Role) modelInfo(ctx context.Context, provider, model string, refresh bool, configured int) (int, codex.Model, error) {
	if providerPresets[provider] == nil {
		return 0, codex.Model{}, fmt.Errorf("unknown provider %q", provider)
	}
	value, _ := r.accounts.catalogs.LoadOrStore(provider, &catalog{})
	c := value.(*catalog)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, codex.Model{}, err
	}
	if c.models[model].Window == 0 {
		saved, err := r.accounts.states.LoadModels(ctx, provider)
		if err != nil {
			return 0, codex.Model{}, err
		}
		c.models = saved
		if c.models == nil {
			c.models = make(map[string]codex.Model)
		}
	}
	known := c.models[model]
	configured = cmp.Or(configured, r.accounts.windows[[2]string{provider, model}])
	old := known.Window
	// A stored window stays while its source still matches the setting.
	current := known.Configured == (configured > 0) && (configured == 0 || old == configured)
	if old > 0 && !refresh && current {
		return old, known, nil
	}
	fresh, err := r.accounts.fetchModels(ctx, config.Target{Provider: provider, Model: model})
	// The setting wins over the provider's list, which then only supplies efforts and tiers.
	if configured > 0 {
		info, listed := fresh[model]
		if !listed {
			info = known
		}
		info.Window, info.Configured = configured, true
		fresh[model], err = info, nil
	}
	if fresh[model].Window <= 0 {
		return old, codex.Model{}, errors.Join(fmt.Errorf("%s/%s: provider 모델 목록에 맥락 크기가 없습니다. 설정의 이 대상에 context_window를 적으세요", provider, model), err)
	}
	// Keep previously known metadata until that particular model is refreshed.
	maps.DeleteFunc(fresh, func(name string, _ codex.Model) bool {
		return name != model && (refresh || c.models[name].Window > 0)
	})
	if err := r.accounts.states.SaveModels(ctx, provider, fresh); err != nil {
		return old, codex.Model{}, err
	}
	maps.Copy(c.models, fresh)
	return old, fresh[model], nil
}

func (pool *accounts) fetchModels(ctx context.Context, t config.Target) (map[string]codex.Model, error) {
	order, _, err := readOrder(pool.dir)
	if err != nil {
		return nil, err
	}
	files, _, err := accountFiles(pool.dir, t.Provider, order)
	if err != nil {
		return nil, err
	}
	models := make(map[string]codex.Model)
	var last error
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a := pool.get(t.Provider, f.key)
		client, err := a.available(t, f, pool.http)
		if err == nil {
			var listed map[string]codex.Model
			listed, err = client.Models(ctx, t.Model)
			maps.Copy(models, listed)
			if models[t.Model].Window > 0 {
				return models, nil
			}
			if _, query := a.outcome(t.Model, codex.Response{}, err); query {
				a.recheck(ctx, client)
			}
		}
		if err != nil {
			last = err
		}
	}
	return models, last
}
