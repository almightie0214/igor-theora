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

// Status returns a zero time for a different set of accounts. A token rotation
// only warrants a retry if the previous lookup failed.
func (c *Catalog) Status(accounts []AccountInfo) (time.Time, error, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status(accounts)
}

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
	if err == nil {
		c.at, c.accounts, c.problem = time.Now(), lookup.accounts, problem
	}
	lookup.problem, lookup.err = problem, err
	c.loading = nil
	close(lookup.done)
}
