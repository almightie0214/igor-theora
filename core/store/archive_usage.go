package store

import (
	"database/sql"
	"errors"
	"io"
)

// Only the fields read by reports go in the projection. A row per archive also
// represents a conversation with no calls, without inventing a call for it.
type archivedCalls []map[string]any

func (calls *archivedCalls) add(row archiveRow) {
	call := make(map[string]any, 10)
	for _, key := range []string{"provider", "model", "account", "role", "recorded_at", "input", "cached_input", "cache_write", "output", "host_cli"} {
		call[key] = row.Values[key]
	}
	*calls = append(*calls, call)
}

// Both reports and scheduled runs read originals still in the database and the
// projection of calls in packs. Archiving and restoring exchange them atomically.
const archivedUsage = `SELECT a.item, j.value->>'provider' provider, j.value->>'model' model,
 j.value->>'account' account, j.value->>'role' role, j.value->>'recorded_at' recorded_at,
 j.value->>'input' input, j.value->>'cached_input' cached_input, j.value->>'cache_write' cache_write,
 j.value->>'output' output, j.value->>'host_cli' host_cli FROM archived_usage a, json_each(a.calls) j`

const withoutUsage = `i.archived_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM archived_usage WHERE item=i.id)`
const archiveScope = `(?1='' OR i.repo=?1) AND i.archived_at>=?2 AND i.created_at<?3`

// MissingUsage only considers packs whose lifetimes overlap the requested period.
func (s *Store) MissingUsage(scope UsageScope) ([]string, error) {
	return readRows(s.db, `SELECT i.id FROM item_lifetimes i WHERE `+withoutUsage+` AND `+archiveScope, scanArchiveID, scope.args()...)
}

func scanArchiveID(r *sql.Rows, id *string) error { return r.Scan(id) }

// MissingRunUsage considers only the runs visible in the schedule list.
func (s *Store) MissingRunUsage() ([]string, error) {
	return readRows(s.db, `SELECT i.id FROM schedules s JOIN item_lifetimes i ON i.id IN
 (SELECT item FROM schedule_runs WHERE schedule=s.id ORDER BY id DESC LIMIT ?) WHERE s.deleted_at IS NULL AND `+withoutUsage, scanArchiveID, keptRuns)
}

// UncountedArchive rechecks under the console's item lock: another reader may
// have filled it in or the person may have reopened or deleted the item.
func (s *Store) UncountedArchive(id string) (ArchiveItem, error) {
	var item ArchiveItem
	err := s.db.QueryRow(`SELECT i.id,i.repo,i.pack_hash FROM item_lifetimes i WHERE i.id=? AND `+withoutUsage, id).Scan(&item.ID, &item.Repo, &item.PackHash)
	if errors.Is(err, sql.ErrNoRows) {
		return ArchiveItem{}, nil
	}
	return item, err
}

// IndexUsage reads the verified rows without holding a database connection.
func (s *Store) IndexUsage(item ArchiveItem, in io.Reader) error {
	calls := archivedCalls{}
	if err := readArchiveRows(item.ID, in, func(row archiveRow) error {
		if row.Table == "usage" {
			calls.add(row)
		}
		return nil
	}); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO archived_usage(item,calls) SELECT i.id,? FROM item_lifetimes i
 WHERE i.id=? AND i.pack_hash=? AND `+withoutUsage, jsonText{calls}, item.ID, item.PackHash)
	return err
}
