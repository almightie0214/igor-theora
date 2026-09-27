package flow

import (
	"context"
	"database/sql"
)

// CallAvailability is a current local reservation snapshot, not remote quota or
// dispatch authority. ReserveCall must still atomically check every dimension.
type CallAvailability struct {
	Available                   bool
	Used, Capacity, Quarantined uint64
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
				var quarantined uint64
				if e := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_call_holds h JOIN flow_call_states s ON s.reservation_id=h.reservation_id WHERE h.kind=? AND h.resource_key=? AND s.state='quarantined'`, resource.kind, resource.key).Scan(&quarantined); e != nil {
					return e
				}
				out.Used, out.Capacity, out.Quarantined = used, capacity, quarantined
			}
		}
		return nil
	})
	return
}
