package provider

import (
	"cmp"
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type candidate struct {
	target config.Target
	file   accountFile
}

// candidates are the role's targets in order, each tried on every account that can answer it
// in its group's order. An account answered by another target before is not tried again.
func (r *Role) candidates(ctx context.Context, order orderDoc, req codex.Request) (list []candidate, loose bool, err error) {
	seen := map[[3]string]bool{}
	pinned := -1
	for _, t := range r.targets {
		serving, err := r.accounts.serving(ctx, order, t, r.name == "judge")
		if err != nil {
			return nil, false, err
		}
		for _, c := range serving {
			if p, _ := r.accounts.providers.Find(c.target.Provider); req.ReadOnly && !p.Held() {
				loose = true
				continue
			}
			key := [3]string{c.target.Provider, c.target.Model, c.file.key}
			if seen[key] {
				continue
			}
			seen[key] = true
			if (codex.Destination{Provider: c.target.Provider, Model: c.target.Model, Account: c.file.key}) == req.Preferred {
				pinned = len(list)
			}
			list = append(list, c)
		}
	}
	if pinned >= 0 {
		first := list[pinned]
		copy(list[1:pinned+1], list[:pinned])
		list[0] = first
	}
	return list, loose, nil
}

// serving lists the accounts that can answer t, in the order of t's group. A provider in the
// group answers t when it is t's own provider, its stored model list names t's model, or it
// takes any model ID of its company. The judge calls APIs only, so it leaves out CLI providers.
func (pool *accounts) serving(ctx context.Context, order orderDoc, t config.Target, judge bool) ([]candidate, error) {
	own, _ := pool.providers.Find(t.Provider)
	var list []candidate
	for _, p := range pool.providers {
		if p.Group() != own.Group() || p.ID != own.ID && (p.JudgeOnly != own.JudgeOnly || judge && p.Transport() == "cli") {
			continue
		}
		if p.ID != own.ID && !p.CompanyModels {
			models, err := pool.states.LoadModels(ctx, p)
			if err != nil {
				return nil, err
			}
			if _, ok := models[t.Model]; !ok {
				continue
			}
		}
		files, _, err := accountFiles(pool.dir, p, order)
		if err != nil {
			return nil, err
		}
		target := t
		target.Provider = p.ID
		if !p.SupportsServiceTier() {
			target.ServiceTier = ""
		}
		for _, f := range files {
			list = append(list, candidate{target, f})
		}
	}
	rank := order.ranks(own.Group())
	slices.SortStableFunc(list, func(a, b candidate) int { return cmp.Compare(rank(a.file.key), rank(b.file.key)) })
	return list, nil
}
