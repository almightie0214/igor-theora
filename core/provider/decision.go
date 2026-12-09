package provider

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// Decision returns the response and the account that produced it. A rejected
// credential is recorded before the next account in the provider's order is tried.
func (roles Roles) Decision(ctx context.Context, target config.Target, body []byte) ([]byte, string, error) {
	pool := roles.pool
	order, _, err := readOrder(pool.dir)
	if err != nil {
		return nil, "", err
	}
	files, _, err := accountFiles(pool.dir, target.Provider, order)
	if err != nil {
		return nil, "", err
	}
	last := codex.ErrNotLoggedIn
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		a := pool.get(target.Provider, f.key)
		client, err := a.available(target, f, pool.http)
		if err != nil {
			last = err
			continue
		}
		data, err := client.Decision(ctx, body)
		if _, rejected := errors.AsType[*codex.ErrProviderRejected](err); !rejected {
			return data, f.key, err
		}
		a.outcome(target.Model, codex.Response{}, err)
		last = err
	}
	return nil, "", last
}
