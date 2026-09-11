package bridge

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
)

var errRoleCatalogChanged = errors.New("role catalog validation failed")

func (h *LocalAPI) publishRoleSettings(ctx context.Context, owner crew.Root, runtime *studio.Store, c crew.PublishCommand) (crew.ConfigRevision, error) {
	if receipt, err := owner.PublishReceipt(ctx, c); !errors.Is(err, sql.ErrNoRows) {
		return receipt, err
	}
	if err := h.authorizeCrewAccounts(ctx, owner, c); err != nil {
		return crew.ConfigRevision{}, err
	}
	base, err := owner.QueryCurrent(ctx, c.Project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return base, err
	}
	if base.Revision != c.ExpectedRevision {
		return crew.ConfigRevision{}, crew.ErrRevisionConflict
	}
	for _, route := range c.Routes {
		if reflect.DeepEqual(base.Registry, c.Registry) && slices.ContainsFunc(base.Routes, func(old crew.RoleRoutePreference) bool { return reflect.DeepEqual(old, route) }) {
			continue
		}
		check, _ := h.roleRouteCheck(crew.ConfigRevision{Registry: c.Registry}, route)
		validation, err := runtime.ValidateRoleRoute(ctx, check)
		if err != nil {
			return crew.ConfigRevision{}, err
		}
		if !validation.Valid {
			return crew.ConfigRevision{}, errRoleCatalogChanged
		}
	}
	return owner.Publish(ctx, c)
}
