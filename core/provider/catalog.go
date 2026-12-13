package provider

import (
	"context"
	"errors"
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
	At      time.Time
	Problem error
	Stale   bool
}

// ReadCatalog reads the models and lookup status under the same lock used to publish them.
func ReadCatalog(ctx context.Context, states StateStore, id string, accounts []AccountInfo) (CatalogSnapshot, error) {
	c := states.Catalog(id)
	c.mu.Lock()
	defer c.mu.Unlock()
	models, err := states.LoadModels(ctx, id)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	at, problem, stale := c.status(accounts)
	return CatalogSnapshot{models, at, problem, stale}, nil
}

// A token rotation only warrants a retry if the previous lookup failed.
func (c *Catalog) status(accounts []AccountInfo) (time.Time, error, bool) {
	same := func(a, b AccountInfo) bool {
		return a.Key == b.Key && a.Kind == b.Kind && a.Email == b.Email && (c.problem == nil || a.Revision == b.Revision)
	}
	if !slices.EqualFunc(c.accounts, accounts, same) {
		return time.Time{}, nil, true
	}
	// Show a release-service failure, but don't let it suppress the next lookup.
	return c.at, c.problem, errors.Is(c.problem, codex.ErrClientVersion) || time.Since(c.at) >= 6*time.Hour
}

func (c *Catalog) refresh(ctx context.Context, accounts []AccountInfo, force bool, query func(context.Context, bool) (error, error)) (error, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.mu.Lock()
		_, problem, stale := c.status(accounts)
		if !force && !stale {
			c.mu.Unlock()
			return problem, nil
		}
		lookup := c.loading
		if lookup == nil {
			// A known model may already have fetched the version before the first catalog.
			lookup = &catalogLookup{done: make(chan struct{}), accounts: accounts}
			c.loading = lookup
			go c.runLookup(context.WithoutCancel(ctx), lookup, force || !c.at.IsZero(), query)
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

func (c *Catalog) runLookup(ctx context.Context, lookup *catalogLookup, refreshVersion bool, query func(context.Context, bool) (error, error)) {
	problem, err := query(ctx, refreshVersion)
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
