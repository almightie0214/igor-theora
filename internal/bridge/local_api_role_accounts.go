package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Project editors receive only redacted global account/model observations.
func (h *LocalAPI) roleAccountChoices(ctx context.Context, _ crew.Root, runtime *studio.Store) (any, error) {
	choices, err := runtime.RoleAccounts(ctx)
	return struct {
		Project flow.ProjectKey
		studio.RoleAccountChoices
	}{h.config.Project, choices}, err
}
