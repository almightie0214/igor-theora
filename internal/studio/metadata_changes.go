package studio

import (
	"context"
	"database/sql"
)

// MetadataChange identifies public projections, never a record or credential.
type MetadataChange uint8

const (
	MetadataExecution MetadataChange = 1 << iota
	MetadataAccounts
	MetadataRotation
)

// metadataLogOnly is local to a transaction; log delivery has its own stream.
const metadataLogOnly MetadataChange = 1 << 7

// SubscribeMetadataChanges registers a bounded, payload-free dirty signal.
// This is deliberately owner-wide: unrelated Project activity may invalidate
// a view, but the caller must still authorize every canonical Project query.
// Register before querying; there is no event history to replay on reconnect.
func (s *Store) SubscribeMetadataChanges() (<-chan MetadataChange, func(), error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return nil, nil, ErrUnavailable
	}
	if s.metadata == nil {
		s.metadata = make(map[chan MetadataChange]struct{})
	}
	changed := make(chan MetadataChange, 1)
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
func (s *Store) metadataWriteCount(ctx context.Context, tx *sql.Tx) int64 {
	if len(s.metadata) == 0 {
		return 0
	}
	var count int64
	if tx.QueryRowContext(ctx, "SELECT total_changes()").Scan(&count) != nil {
		return -1
	}
	return count
}

func (s *Store) metadataChanged(ctx context.Context, tx *sql.Tx, before int64) bool {
	after := s.metadataWriteCount(ctx, tx)
	return before < 0 || after < 0 || after != before
}

// Publish only after COMMIT, while writer still fences new registrations.
func (s *Store) publishMetadataChanges(changed bool) {
	if !changed || s.metadataPending == metadataLogOnly {
		return
	}
	change := s.metadataPending
	if change == 0 {
		change = MetadataExecution
	}
	for listener := range s.metadata {
		pending := change
		// Preserve every category when a slow consumer already has a pending wake.
		select {
		case previous := <-listener:
			pending |= previous
		default:
		}
		listener <- pending
	}
}

func (s *Store) closeMetadataChanges() {
	for listener := range s.metadata {
		close(listener)
	}
	s.metadata = nil
}
