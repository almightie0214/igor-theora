package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (r *Role) Window(ctx context.Context, provider, model string) (int, error) {
	if codex.IsCLI(provider) {
		p, _ := r.accounts.providers.Find(provider)
		models, err := r.accounts.states.LoadModels(ctx, p)
		return models[model].Window, err
	}
	info, err := r.modelInfo(ctx, provider, model)
	return info.Window, err
}

func (r *Role) RefreshWindow(ctx context.Context, provider, model string) (int, int, error) {
	p, _ := r.accounts.providers.Find(provider)
	before, err := r.accounts.states.LoadModels(ctx, p)
	if err != nil {
		return 0, 0, err
	}
	info, err := r.lookupModel(ctx, provider, model, true)
	return before[model].Window, info.Window, err
}

func usableModel(provider, model string, info codex.Model) (codex.Model, error) {
	if info.Window <= 0 && !codex.IsCLI(provider) {
		return codex.Model{}, lang.Errorf("%s/%s: provider 모델 목록에 컨텍스트 크기가 없습니다. 설정의 이 대상에 context_window를 적으세요", provider, model)
	}
	return info, nil
}

func (r *Role) modelInfo(ctx context.Context, id, model string) (codex.Model, error) {
	p, _ := r.accounts.providers.Find(id)
	known, err := r.accounts.states.LoadModels(ctx, p)
	if err != nil || known[model].Window > 0 {
		return known[model], err
	}
	return r.lookupModel(ctx, id, model, false)
}

func (r *Role) lookupModel(ctx context.Context, id, model string, force bool) (codex.Model, error) {
	p, ok := r.accounts.providers.Find(id)
	if !ok || p.JudgeOnly {
		return codex.Model{}, lang.Errorf("일반 모델 목록을 지원하지 않는 provider %q", id)
	}
	lookupErr, err := r.accounts.refreshCatalog(ctx, p, model, force)
	if err != nil {
		return codex.Model{}, err
	}
	known, err := r.accounts.states.LoadModels(ctx, p)
	if err != nil {
		return codex.Model{}, err
	}
	info, exists := known[model]
	if info.Window > 0 && (lookupErr == nil || info.Configured) {
		return info, nil
	}
	reason := lang.Errorf("목록에 없음")
	switch {
	case accountBlocked(lookupErr):
		return codex.Model{}, lookupErr
	case lookupErr != nil:
		reason = lang.Errorf("목록 조회 실패")
	case exists:
		reason = lang.Errorf("목록에 컨텍스트 크기가 없습니다. 설정의 이 대상에 context_window를 적으세요")
	}
	problem := &codex.ErrTargetSetting{Role: r.name, Target: id + "/" + model, Reason: reason}
	if lookupErr != nil {
		return codex.Model{}, fmt.Errorf("%w: %w", problem, lookupErr)
	}
	return codex.Model{}, problem
}

type modelRefresh struct {
	before, after  map[string]codex.Model
	lookupErr, err error
}

func (pool *accounts) refreshSnapshot(ctx context.Context, id string) (result modelRefresh) {
	p, _ := pool.providers.Find(id)
	result.before, result.err = pool.states.LoadModels(ctx, p)
	if result.err != nil {
		return
	}
	if result.lookupErr, result.err = pool.refreshCatalog(ctx, p, "", true); result.err != nil {
		return
	}
	result.after, result.err = pool.states.LoadModels(ctx, p)
	return
}

// RefreshCatalog also works before the first role has been configured.
func RefreshCatalog(ctx context.Context, dir string, p codex.Provider, client *http.Client, states StateStore, force bool) error {
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
		defer client.CloseIdleConnections()
	}
	pool := &accounts{providers: Registry{p}, dir: dir, http: client, states: states, files: map[string]*account{}, report: func(error) {}}
	lookupErr, err := pool.refreshCatalog(ctx, p, "", force)
	return errors.Join(lookupErr, err)
}

// A provider lookup failure leaves manual windows usable. Filesystem and store errors are fatal.
func (pool *accounts) refreshCatalog(ctx context.Context, p codex.Provider, model string, force bool) (lookupErr, err error) {
	order, _, err := readOrder(pool.dir)
	if err != nil {
		return nil, err
	}
	files, _, err := accountFiles(pool.dir, p, order)
	if err != nil {
		return nil, err
	}
	var accounts []AccountInfo
	for _, file := range files {
		if info, ok := file.info(p); ok {
			accounts = append(accounts, info)
		}
	}
	catalog := pool.states.Catalog(p.CatalogKey())
	return catalog.refresh(ctx, accounts, force, func(shared context.Context) (error, error) {
		return pool.queryCatalog(shared, catalog, p, model, files)
	})
}

func (pool *accounts) queryCatalog(ctx context.Context, catalog *Catalog, p codex.Provider, model string, files []accountFile) (lookupErr, err error) {
	if len(files) == 0 {
		return catalog.publish(ErrNoAccount, nil)
	}
	save := func(from []accountFile, listed map[string]codex.Model, problem error) (error, error) {
		return catalog.publish(problem, func() error {
			return pool.withRegisteredAccount(ctx, from, func() error { return pool.states.SaveModels(ctx, p, listed) })
		})
	}
	if p.Transport() == "cli" {
		for _, f := range files {
			cmd := f.command(p)
			var models map[string]codex.Model
			lookupErr = withCLIAccount(ctx, cmd, func() (e error) {
				models, e = cmd.Models(ctx)
				return e
			})
			if lookupErr != nil {
				continue
			}
			if f.path == "" {
				return catalog.publish(nil, func() error { return pool.states.SaveModels(ctx, p, models) })
			}
			return save([]accountFile{f}, models, nil)
		}
		return catalog.publish(lookupErr, nil)
	}
	if p.Models != nil {
		listed := make(map[string]codex.Model, len(p.Models))
		for _, name := range p.Models {
			listed[name] = codex.Model{}
		}
		for _, f := range files {
			if _, authErr := f.auth(p); authErr != nil {
				lookupErr = authErr
				continue
			}
			return save([]accountFile{f}, listed, nil)
		}
		return catalog.publish(lookupErr, nil)
	}
	var refresh sync.Once
	t := config.Target{Provider: p.ID, Model: model}
	for _, f := range files {
		listed, failure, err := pool.queryAccountModels(ctx, t, f, &refresh)
		if err != nil {
			return nil, err
		}
		if failure != nil {
			lookupErr = failure
			continue
		}
		_, err = save([]accountFile{f}, listed, nil)
		if errors.Is(err, ErrNoAccount) {
			lookupErr = err
			continue
		}
		return nil, err
	}
	// Keep the last list while applying overrides for a provider without a usable catalog.
	lookupErr, err = save(files, nil, lookupErr)
	if errors.Is(err, ErrNoAccount) {
		return catalog.publish(ErrNoAccount, nil)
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

func (pool *accounts) queryAccountModels(ctx context.Context, t config.Target, f accountFile, refresh *sync.Once) (models map[string]codex.Model, lookupErr, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	a := pool.get(t.Provider, f.key)
	client, err := a.available(t, f, pool.http)
	if err != nil {
		return nil, err, nil
	}
	listed, lookupErr := client.Models(ctx, t.Model, refresh)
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
