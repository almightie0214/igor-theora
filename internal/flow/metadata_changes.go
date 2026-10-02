package flow

import (
	"context"
	"database/sql"
)

// SubscribeMetadataChanges registers a bounded, payload-free dirty signal.
// This is deliberately owner-wide: unrelated Project activity may invalidate
// a view, but the caller must still authorize every canonical Project query.
// Register before querying; there is no event history to replay on reconnect.
func (r Root) SubscribeMetadataChanges() (<-chan struct{}, func(), error) {
	if r.store == nil {
		return nil, nil, ErrRuntimeUnavailable
	}
	s := r.store
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return nil, nil, ErrRuntimeUnavailable
	}
	if s.metadata == nil {
		s.metadata = make(map[chan struct{}]struct{})
	}
	changed := make(chan struct{}, 1)
	s.metadata[changed] = struct{}{}
	cancel := func() {
		s.writer.Lock()
		defer s.writer.Unlock()
		delete(s.metadata, changed)
	}
	return changed, cancel, nil
}

// SQLite total_changes is connection-local and includes triggers. Read it on
// the transaction's own connection, so reads and receipt replays stay silent.
// Failed counter reads conservatively invalidate after a successful commit.
func (s *store) metadataWriteCount(ctx context.Context, tx *sql.Tx) int64 {
	if len(s.metadata) == 0 {
		return 0
	}
	var count int64
	if tx.QueryRowContext(ctx, "SELECT total_changes()").Scan(&count) != nil {
		return -1
	}
	return count
}

func (s *store) metadataChanged(ctx context.Context, tx *sql.Tx, before int64) bool {
	after := s.metadataWriteCount(ctx, tx)
	return before < 0 || after < 0 || after != before
}

// Publish only after COMMIT, while writer still fences new registrations.
func (s *store) publishMetadataChanges(changed bool) {
	if !changed {
		return
	}
	for listener := range s.metadata {
		select {
		case listener <- struct{}{}:
		default:
		}
	}
}

func (s *store) closeMetadataChanges() {
	for listener := range s.metadata {
		close(listener)
	}
	s.metadata = nil
}
