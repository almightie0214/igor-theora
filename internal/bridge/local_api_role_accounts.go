package bridge

import (
	"context"
	"database/sql"
	"errors"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"slices"
)

// This read is available to Project editors without global account admin power.
// Account eligibility is derived exclusively from trusted host/Crew state.
func (h *LocalAPI) roleAccountChoices(ctx context.Context, owner crew.Root, runtime *studio.Store) (any, error) {
	project := crew.ProjectKey(h.config.Project)
	connected, err := owner.ConnectedAccounts(ctx, project)
	if err != nil {
		return nil, err
	}
	config, err := owner.QueryCurrent(ctx, project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	allowed := slices.Clone(h.config.RoleAccounts)
	for _, id := range connected {
		allowed = append(allowed, studio.AccountID(id))
	}
	for _, route := range config.Routes {
		for _, id := range roleAccounts(route) {
			allowed = append(allowed, studio.AccountID(id))
		}
	}
	slices.Sort(allowed)
	choices, err := runtime.RoleAccounts(ctx, slices.Compact(allowed))
	return struct {
		Project flow.ProjectKey
		studio.RoleAccountChoices
	}{h.config.Project, choices}, err
}
