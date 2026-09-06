package flow

import (
	"context"
	"database/sql"
)

// CallAvailability is a current local reservation snapshot, not remote quota or
// dispatch authority. ReserveCall must still atomically check every dimension.
type CallAvailability struct {
	Available      bool
	Used, Capacity uint64
}

func (r Root) CallAvailability(ctx context.Context, route CallRoute) (out CallAvailability, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if !route.valid() {
		return out, ErrCallRoute
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var count int
		if e := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_call_routes WHERE route=?`, canonicalJSON(route)).Scan(&count); e != nil {
			return e
		}
		if count != 1 {
			return ErrCallRoute
		}
		out.Available = true
		for _, resource := range route.resources(CallLimits{}) {
			var capacity, used uint64
			if e := tx.QueryRowContext(ctx, `SELECT capacity FROM flow_call_resources WHERE kind=? AND resource_key=?`, resource.kind, resource.key).Scan(&capacity); e != nil {
				return e
			}
			if e := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_call_holds WHERE kind=? AND resource_key=?`, resource.kind, resource.key).Scan(&used); e != nil {
				return e
			}
			if used >= capacity {
				out.Available = false
			}
			if resource.kind == "account" {
				out.Used, out.Capacity = used, capacity
			}
		}
		return nil
	})
	return
}
