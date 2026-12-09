package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func (r *Role) Window(ctx context.Context, provider, model string) (int, error) {
	_, info, err := r.modelInfo(ctx, provider, model, false)
	return info.Window, err
}

func (r *Role) RefreshWindow(ctx context.Context, provider, model string) (int, int, error) {
	old, info, err := r.modelInfo(ctx, provider, model, true)
	return old, info.Window, err
}

func usableModel(provider, model string, info codex.Model) (codex.Model, error) {
	if info.Window <= 0 {
		return codex.Model{}, fmt.Errorf("%s/%s: provider 모델 목록에 컨텍스트 크기가 없습니다. 설정의 이 대상에 context_window를 적으세요", provider, model)
	}
	return info, nil
}

func (r *Role) modelInfo(ctx context.Context, id, model string, refresh bool) (int, codex.Model, error) {
	p, ok := codex.ProviderByID(id)
	if !ok || p.JudgeOnly {
		return 0, codex.Model{}, fmt.Errorf("일반 모델 목록을 지원하지 않는 provider %q", id)
	}
	pool := r.accounts
	// Share a lookup across the roles of this pool. The database remains the only cache.
	value, _ := pool.catalogLocks.LoadOrStore(id, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	known, err := pool.states.LoadModels(ctx, id)
	if err != nil {
		return 0, codex.Model{}, err
	}
	info, exists := known[model]
	old := info.Window
	if !refresh && exists {
		info, err = usableModel(id, model, info)
		return old, info, err
	}
	lookupErr, err := pool.refreshCatalog(ctx, p, model)
	if err != nil {
		return old, codex.Model{}, err
	}
	known, err = pool.states.LoadModels(ctx, id)
	if err != nil {
		return old, codex.Model{}, err
	}
	if lookupErr != nil && !known[model].Configured {
		return old, codex.Model{}, lookupErr
	}
	info, err = usableModel(id, model, known[model])
	return old, info, err
}

type modelRefresh struct {
	before, after  map[string]codex.Model
	lookupErr, err error
}

func (pool *accounts) refreshSnapshot(ctx context.Context, id string) (result modelRefresh) {
	result.before, result.err = pool.states.LoadModels(ctx, id)
	if result.err != nil {
		return
	}
	p, _ := codex.ProviderByID(id)
	if result.lookupErr, result.err = pool.refreshCatalog(ctx, p, ""); result.err != nil {
		return
	}
	result.after, result.err = pool.states.LoadModels(ctx, id)
	return
}

// RefreshCatalog also works before the first role has been configured.
func RefreshCatalog(ctx context.Context, dir string, p codex.Provider, client *http.Client, states StateStore) error {
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
		defer client.CloseIdleConnections()
	}
	pool := &accounts{dir: dir, http: client, states: states, files: map[string]*account{}, progress: io.Discard}
	lookupErr, err := pool.refreshCatalog(ctx, p, "")
	return errors.Join(lookupErr, err)
}

// A provider lookup failure leaves manual windows usable. Filesystem and store errors are fatal.
func (pool *accounts) refreshCatalog(ctx context.Context, p codex.Provider, model string) (lookupErr, err error) {
	order, _, err := readOrder(pool.dir)
	if err != nil {
		return nil, err
	}
	files, _, err := accountFiles(pool.dir, p.ID, order)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return ErrNoAccount, nil
	}
	save := func(from []accountFile, listed map[string]codex.Model) error {
		return pool.withRegisteredAccount(ctx, from, func() error { return pool.states.SaveModels(ctx, p.ID, listed) })
	}
	if p.Models != nil {
		listed := make(map[string]codex.Model, len(p.Models))
		for _, name := range p.Models {
			listed[name] = codex.Model{}
		}
		for _, f := range files {
			if _, authErr := f.auth(p.ID); authErr != nil {
				lookupErr = authErr
				continue
			}
			return nil, save([]accountFile{f}, listed)
		}
		return nil, lookupErr
	}
	t := config.Target{Provider: p.ID, Model: model}
	for _, f := range files {
		listed, failure, err := pool.queryAccountModels(ctx, t, f)
		if err != nil {
			return nil, err
		}
		if failure != nil {
			lookupErr = failure
			continue
		}
		err = save([]accountFile{f}, listed)
		if errors.Is(err, ErrNoAccount) {
			lookupErr = err
			continue
		}
		return nil, err
	}
	// Keep the last list while applying overrides for a provider without a usable catalog.
	err = save(files, nil)
	if errors.Is(err, ErrNoAccount) {
		return ErrNoAccount, nil
	}
	return lookupErr, err
}

// Account numbers are never reused. Only publish a lookup's result if an account
// that supplied it is still present. Logout holds the exclusive side during cleanup.
func (pool *accounts) withRegisteredAccount(ctx context.Context, files []accountFile, save func() error) (err error) {
	unlock, err := fileio.LockFile(ctx, filepath.Join(pool.dir, "accounts.lock"), false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	for _, file := range files {
		if _, err := os.Stat(file.path); err == nil {
			return save()
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return ErrNoAccount
}

func (pool *accounts) queryAccountModels(ctx context.Context, t config.Target, f accountFile) (models map[string]codex.Model, lookupErr, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	a := pool.get(t.Provider, f.key)
	client, err := a.available(t, f, pool.http)
	if err != nil {
		return nil, err, nil
	}
	listed, lookupErr := client.Models(ctx, t.Model)
	if lookupErr == nil {
		return listed, nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var recheck bool
	err = pool.withRegisteredAccount(ctx, []accountFile{f}, func() error {
		_, recheck = a.outcome(t.Model, codex.Response{}, lookupErr)
		return nil
	})
	if errors.Is(err, ErrNoAccount) {
		return nil, err, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if recheck {
		a.recheck(ctx, client, f)
	}
	return nil, lookupErr, nil
}
