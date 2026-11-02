package engine

import "github.com/almightie0214/igor-theora/core/store"

func runByID(runs []store.Run, id int64) *store.Run {
	for i := range runs {
		if runs[i].ID == id {
			return &runs[i]
		}
	}
	return nil
}
