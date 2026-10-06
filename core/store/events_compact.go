package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
)

// CompactStats counts whole runs and main database file bytes after checkpointing.
type CompactStats struct {
	Changed, Skipped, Failed int
	BeforeBytes, AfterBytes  int64
}

// CompactEvents visits runs without holding a database cursor during conversion.
// Failed runs are left unchanged, reported, and do not stop later conversions.
func (s *Store) CompactEvents(ctx context.Context, convert func([]Event) ([]json.RawMessage, error), report func(int64, error)) (CompactStats, error) {
	var stats CompactStats
	path, err := s.databaseFile(ctx)
	if err != nil {
		return stats, err
	}
	stats.BeforeBytes, err = s.databaseBytes(ctx, path)
	if err != nil {
		return stats, err
	}
	ids, err := s.eventRunIDs(ctx)
	if err != nil {
		return stats, err
	}
	for _, id := range ids {
		events, err := s.Events(ctx, id)
		var payloads []json.RawMessage
		if err == nil {
			payloads, err = convert(events)
		}
		if err == nil && payloads != nil {
			err = s.ReplaceRequestPayloads(ctx, id, payloads)
		}
		switch {
		case err != nil:
			stats.Failed++
			if report != nil {
				report(id, err)
			}
		case payloads == nil:
			stats.Skipped++
		default:
			stats.Changed++
		}
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM"); err != nil {
		return stats, fmt.Errorf("vacuum events database: %w", err)
	}
	stats.AfterBytes, err = s.databaseBytes(ctx, path)
	return stats, err
}

func (s *Store) eventRunIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM runs ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("query compact runs: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read compact run: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) databaseFile(ctx context.Context) (string, error) {
	var seq int
	var name, path string
	if err := s.db.QueryRowContext(ctx, "PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		return "", fmt.Errorf("read database path: %w", err)
	}
	return path, nil
}

func (s *Store) databaseBytes(ctx context.Context, path string) (int64, error) {
	var busy, pages, written int
	if err := s.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &pages, &written); err != nil {
		return 0, fmt.Errorf("checkpoint database: %w", err)
	}
	if busy != 0 {
		return 0, fmt.Errorf("database checkpoint busy")
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, fmt.Errorf("stat database: %w", err)
	}
	return info.Size(), nil
}
