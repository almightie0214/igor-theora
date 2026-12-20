package provider

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// Decision returns the response and the account that produced it. A rejected
// credential is recorded before the next account in the provider's order is tried.
func (roles Roles) Decision(ctx context.Context, target config.Target, body []byte, usage func([]byte) codex.Usage) ([]byte, string, error) {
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
		finish, e := codex.BeginAttempt(ctx, codex.Destination{Provider: target.Provider, Model: target.Model, Account: f.key})
		if e != nil {
			return nil, "", e
		}
		data, err := client.Decision(ctx, body)
		var res *codex.Response
		if err == nil {
			res = &codex.Response{Usage: usage(data)}
		} else if _, rejected := errors.AsType[*codex.ErrProviderRejected](err); !rejected {
			res = &codex.Response{}
		}
		if e = finish(res); e != nil {
			return nil, "", e
		}
		if _, rejected := errors.AsType[*codex.ErrProviderRejected](err); !rejected {
			return data, f.key, err
		}
		a.outcome(target.Model, codex.Response{}, err)
		last = err
	}
	return nil, "", last
}

func (roles Roles) LookupUsage(ctx context.Context, d codex.Destination, id string) (codex.Usage, bool, error) {
	if d.Provider != "codex" {
		return codex.Usage{}, false, nil
	}
	files, _, err := accountFiles(roles.pool.dir, d.Provider, orderDoc{})
	if err != nil {
		return codex.Usage{}, false, err
	}
	for _, file := range files {
		if file.key != d.Account {
			continue
		}
		auth, e := file.auth(d.Provider)
		if e != nil {
			return codex.Usage{}, false, e
		}
		return codex.NewClient(auth, codex.CodexOptions(auth), roles.pool.http).LookupUsage(ctx, id)
	}
	return codex.Usage{}, false, errors.New("사용량 확인에 기존 계정이 필요합니다")
}
