// Package crew owns agents, roles, skills, and tool authority.
// It does not select runtime providers or write Flow or Studio state.
package crew

import (
	"context"
	"database/sql"
	"errors"
)

// ErrRuntimeUnavailable means Crew has not opened or has stopped admission.
var ErrRuntimeUnavailable = errors.New("Crew runtime unavailable")

// Root exposes Crew commands without exposing its borrowed database or schema.
// Copies share transaction admission and shutdown state.
type Root struct{ store *Store }

// New constructs an inactive Crew root; commands fail closed until Open.
func New() Root { return Root{} }

// Open initializes Crew-owned storage. Bridge retains database ownership.
func Open(ctx context.Context, db *sql.DB) (Root, error) {
	store, err := OpenStore(ctx, db)
	if err != nil {
		return Root{}, err
	}
	return Root{store: store}, nil
}

func (r Root) Publish(ctx context.Context, command PublishCommand) (ConfigRevision, error) {
	if r.store == nil {
		return ConfigRevision{}, ErrRuntimeUnavailable
	}
	return r.store.Publish(ctx, command)
}

func (r Root) Query(ctx context.Context, project ProjectKey, revision uint64) (ConfigRevision, error) {
	if r.store == nil {
		return ConfigRevision{}, ErrRuntimeUnavailable
	}
	return r.store.Query(ctx, project, revision)
}

func (r Root) Resolve(ctx context.Context, request ResolveRequest) (CrewSnapshot, error) {
	if r.store == nil {
		return CrewSnapshot{}, ErrRuntimeUnavailable
	}
	return r.store.Resolve(ctx, request)
}

// Shutdown waits for the active transaction and rejects subsequent storage access.
// It is idempotent and does not close the caller-owned database.
func (r Root) Shutdown() {
	if r.store == nil {
		return
	}
	r.store.writer.Lock()
	defer r.store.writer.Unlock()
	r.store.closed = true
	r.store.closeMetadataChanges()
}
