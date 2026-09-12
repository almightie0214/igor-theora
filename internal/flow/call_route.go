package flow

import (
	"context"
	"database/sql"
	"errors"
	"unicode/utf8"
)

var ErrCallRoute = errors.New("invalid or unconfigured call route")

// CallRoute contains canonical opaque identities, never aliases or credentials.
// Studio resolves aliases to quota identity before trusted composition registers
// routes. Resources are global to the Bridge database, not scoped by Project.
type CallRoute struct{ Provider, Group, Account, Model string }
type CallLimits struct{ Provider, Group, Account, Model uint32 }
type callResource struct {
	kind, key string
	capacity  uint32
}

func (r CallRoute) resources(l CallLimits) []callResource {
	return []callResource{
		{"provider", string(canonicalJSON([]string{r.Provider})), l.Provider},
		{"group", string(canonicalJSON([]string{r.Provider, r.Group})), l.Group},
		{"account", string(canonicalJSON([]string{r.Provider, r.Account})), l.Account},
		{"model", string(canonicalJSON([]string{r.Provider, r.Model})), l.Model},
	}
}
func validCallText(s string) bool { return !blank(s) && len(s) <= 1024 && utf8.ValidString(s) }
func (r CallRoute) valid() bool {
	return validCallText(r.Provider) && validCallText(r.Group) && validCallText(r.Account) && validCallText(r.Model)
}

// ConfigureCallRoute is a trusted server composition boundary, not an invocation
// caller API. Registration is immutable/idempotent; conflicting global limits
// fail closed. Policy updates and Studio registry wiring are separate work.
func (r Root) ConfigureCallRoute(ctx context.Context, route CallRoute, limits CallLimits) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if !route.valid() {
		return ErrCallRoute
	}
	return r.store.write(ctx, func(tx *sql.Tx) error {
		for _, res := range route.resources(limits) {
			if res.capacity == 0 {
				return ErrCallRoute
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO flow_call_resources VALUES(?,?,?)", res.kind, res.key, res.capacity); err != nil {
				return err
			}
			var capacity uint32
			if err := tx.QueryRowContext(ctx, "SELECT capacity FROM flow_call_resources WHERE kind=? AND resource_key=?", res.kind, res.key).Scan(&capacity); err != nil {
				return err
			}
			if capacity != res.capacity {
				return ErrCallRoute
			}
		}
		_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO flow_call_routes VALUES(?)", canonicalJSON(route))
		return err
	})
}

// EnsureCallRoute initializes missing resources for a newly usable model/account.
// Existing capacities and reservations remain authoritative, including tighter
// limits configured by another Project sharing this Bridge database.
func (r Root) EnsureCallRoute(ctx context.Context, route CallRoute, defaults CallLimits) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if !route.valid() {
		return ErrCallRoute
	}
	return r.store.write(ctx, func(tx *sql.Tx) error {
		for _, resource := range route.resources(defaults) {
			if resource.capacity == 0 {
				return ErrCallRoute
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO flow_call_resources VALUES(?,?,?)", resource.kind, resource.key, resource.capacity); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO flow_call_routes VALUES(?)", canonicalJSON(route))
		return err
	})
}
