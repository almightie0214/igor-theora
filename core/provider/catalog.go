package provider

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Catalog tracks provider lookups for one open store. Models remain in the database.
type Catalog struct {
	mu       sync.Mutex
	at       time.Time
	accounts []AccountInfo
	problem  error
	loading  *catalogLookup
}

type catalogLookup struct {
	done         chan struct{}
	accounts     []AccountInfo
	problem, err error
}

// CatalogSnapshot pairs a provider's stored models with their lookup status.
type CatalogSnapshot struct {
	Models  map[string]codex.Model
	Problem error
	Stale   bool
}

// ReadCatalog reads the models and lookup status under the same lock used to publish them.
func ReadCatalog(ctx context.Context, states StateStore, p codex.Provider, accounts []AccountInfo) (CatalogSnapshot, error) {
	c := states.Catalog(p.CatalogKey())
	c.mu.Lock()
	defer c.mu.Unlock()
	models, err := states.LoadModels(ctx, p)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	problem, stale := c.status(accounts)
	return CatalogSnapshot{models, problem, stale}, nil
}

func (c *Catalog) status(accounts []AccountInfo) (error, bool) {
	same := func(a, b AccountInfo) bool {
		return a.Key == b.Key && a.Kind == b.Kind && a.Email == b.Email && a.Revision == b.Revision
	}
	if !slices.EqualFunc(c.accounts, accounts, same) {
		return nil, true
	}
	return c.problem, time.Since(c.at) >= 6*time.Hour
}

func (c *Catalog) refresh(ctx context.Context, accounts []AccountInfo, force bool, query func(context.Context) (error, error)) (error, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.mu.Lock()
		problem, stale := c.status(accounts)
		if !force && !stale {
			c.mu.Unlock()
			return problem, nil
		}
		lookup := c.loading
		if lookup == nil {
			lookup = &catalogLookup{done: make(chan struct{}), accounts: accounts}
			c.loading = lookup
			go c.runLookup(context.WithoutCancel(ctx), lookup, query)
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-lookup.done:
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if slices.Equal(lookup.accounts, accounts) {
				return lookup.problem, lookup.err
			}
			force = false
		}
	}
}

func (c *Catalog) runLookup(ctx context.Context, lookup *catalogLookup, query func(context.Context) (error, error)) {
	problem, err := query(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	lookup.problem, lookup.err = problem, err
	c.loading = nil
	close(lookup.done)
}

// A failed save leaves the previous lookup visible while another account is tried.
func (c *Catalog) publish(problem error, save func() error) (error, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if save != nil {
		if err := save(); err != nil {
			return problem, err
		}
	}
	c.at, c.accounts, c.problem = time.Now(), c.loading.accounts, problem
	return problem, nil
}
