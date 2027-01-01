package provider

import (
	"context"
	"errors"
	"os"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Judges are the models that judge, in order: those the settings name or, while none of them has an account, a model of
// each judge-only provider that has one and then, for each model of work, the quick one of its company and that model
// itself. What is judged so goes to no company that the work does not go to. For a text to write, a judge-only model
// counts as one without an account.
func (roles Roles) Judges(ctx context.Context, home string, work *Role, write bool) ([]config.Target, error) {
	settings, err := ReadCheckedRoles(home)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	pool := roles.pool
	order, _, err := readOrder(pool.dir)
	if err != nil {
		return nil, err
	}
	serving := func(t config.Target) ([]candidate, error) {
		if p, _ := pool.providers.Find(t.Provider); p.JudgeOnly && write {
			return nil, nil
		}
		return pool.serving(ctx, order, t, true)
	}
	for _, t := range settings.Judge {
		if able, err := serving(t); err != nil || len(able) > 0 {
			return settings.Judge, err
		}
	}
	var others, judges []config.Target
	for _, p := range pool.providers {
		if p.JudgeOnly {
			others = append(others, config.Target{Provider: p.ID, Model: p.Models[0]})
		}
	}
	for _, t := range append(others, roles.atHand(work)...) {
		able, err := serving(t)
		if err != nil {
			return nil, err
		}
		if len(able) == 0 {
			continue
		}
		p, _ := pool.providers.Find(able[0].target.Provider)
		models, err := pool.states.LoadModels(ctx, p)
		if err != nil {
			return nil, err
		}
		if slices.Contains(models[t.Model].Efforts, "low") { // The work stands still until it has answered.
			t.Effort = "low"
		}
		judges = append(judges, t)
	}
	return judges, nil
}

// atHand has, for each model of work, the quick one of its company and the model itself.
func (roles Roles) atHand(work *Role) (models []config.Target) {
	if work == nil {
		return nil
	}
	for _, t := range work.targets {
		p, _ := roles.pool.providers.Find(t.Provider)
		if quick := roles.auto.quick(p.Group()); quick.Model != "" && quick.Model != t.Model {
			models = append(models, quick)
		}
		models = append(models, t)
	}
	return models
}

// Decision returns the response and the account that produced it. A rejected
// credential is recorded before the next account in the provider's order is tried.
func (roles Roles) Decision(ctx context.Context, target config.Target, body []byte, usage func([]byte) codex.Usage) ([]byte, string, error) {
	pool := roles.pool
	order, _, err := readOrder(pool.dir)
	if err != nil {
		return nil, "", err
	}
	p, _ := pool.providers.Find(target.Provider)
	files, _, err := accountFiles(pool.dir, p, order)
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
	if d.Provider != "openai" {
		return codex.Usage{}, false, nil
	}
	p, _ := roles.pool.providers.Find(d.Provider)
	files, _, err := accountFiles(roles.pool.dir, p, orderDoc{})
	if err != nil {
		return codex.Usage{}, false, err
	}
	for _, file := range files {
		if file.key != d.Account {
			continue
		}
		auth, e := file.auth(p)
		if e != nil {
			return codex.Usage{}, false, e
		}
		return codex.NewClient(auth, codex.OpenAIOptions(), roles.pool.http).LookupUsage(ctx, id)
	}
	return codex.Usage{}, false, lang.Errorf("사용량 확인에 기존 계정이 필요합니다")
}
