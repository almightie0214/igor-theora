package provider

import (
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type candidate struct {
	target config.Target
	file   accountFile
}

func (r *Role) candidates(order orderDoc, req codex.Request) ([]candidate, error) {
	var list []candidate
	pinned := -1
	for _, t := range r.targets {
		p, _ := r.accounts.providers.Find(t.Provider)
		files, _, err := accountFiles(r.accounts.dir, p, order)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if (codex.Destination{Provider: t.Provider, Model: t.Model, Account: f.key}) == req.Preferred {
				pinned = len(list)
			}
			list = append(list, candidate{t, f})
		}
	}
	if pinned >= 0 {
		first := list[pinned]
		copy(list[1:pinned+1], list[:pinned])
		list[0] = first
	}
	return list, nil
}
