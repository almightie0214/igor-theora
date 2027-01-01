package store

import (
	"cmp"
	"database/sql"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type ArchiveItem struct {
	LandingPending                                           bool
	ID, Repo, Title, Status, CreatedAt, OpenedAt, ArchivedAt string
	Folder                                                   string // where it works, the project's but for one with a worktree
	PackHash                                                 string // empty while an archived item is not compressed yet
	Dir                                                      string
	Changes                                                  int // the files that only its archive has
}

func nextItem(tx *sql.Tx, prefix, at string) (string, error) {
	var id string
	if err := tx.QueryRow(`INSERT INTO item_sequences VALUES(?,1) ON CONFLICT(prefix)
		DO UPDATE SET last_number=last_number+1 RETURNING prefix||last_number`, prefix).Scan(&id); err != nil {
		return "", err
	}
	_, err := tx.Exec("INSERT INTO item_lifetimes(id,created_at,opened_at) VALUES(?,?,?)", id, at, at)
	return id, err
}

const retentionSQL = `SELECT i.landing_pending,i.id,coalesce(i.repo,t.repo,c.repo),coalesce(i.title,t.spec->>'title',c.title,''),
 coalesce(i.status,t.status,(SELECT role FROM events WHERE conversation_id=c.id AND kind='status' ORDER BY id DESC LIMIT 1),'idle'),
 i.created_at,i.opened_at,coalesce(i.archived_at,''),coalesce(i.pack_hash,''),coalesce(t.run_dir,c.dir,''),
 coalesce((SELECT folder FROM worktrees WHERE conversation_id=c.id),''),coalesce((SELECT files FROM archived_changes WHERE conversation_id=i.id),0)
 FROM item_lifetimes i LEFT JOIN tasks t ON t.id=i.id LEFT JOIN conversations c ON c.id=i.id`

func scanItem(row interface{ Scan(...any) error }, item *ArchiveItem) error {
	err := row.Scan(&item.LandingPending, &item.ID, &item.Repo, &item.Title, &item.Status, &item.CreatedAt, &item.OpenedAt, &item.ArchivedAt, &item.PackHash, &item.Dir, &item.Folder, &item.Changes)
	item.Folder = fileio.NormalizedPath(cmp.Or(item.Folder, item.Repo))
	return err
}

func (s *Store) RetentionItems() ([]ArchiveItem, error) {
	return readRows(s.db, retentionSQL+" WHERE i.id"+notOnSide+" ORDER BY i.id", func(r *sql.Rows, item *ArchiveItem) error { return scanItem(r, item) })
}

func (s *Store) ArchiveItem(id string) (ArchiveItem, error) {
	var item ArchiveItem
	err := scanItem(s.db.QueryRow(retentionSQL+" WHERE i.id=?", id), &item)
	return item, err
}

func (s *Store) TouchItem(id string) error {
	return changedOne(s.exec("UPDATE item_lifetimes SET opened_at=? WHERE id=? AND archived_at IS NULL", stamp(), id))
}

func (s *Store) DeleteArchived(id string) error {
	return s.write(func(tx *sql.Tx) error {
		if err := s.removeArchivedTaskLock(tx, id); err != nil {
			return err
		}
		return changedOne(tx.Exec("DELETE FROM item_lifetimes WHERE id=? AND landing_pending=0 AND archived_at IS NOT NULL", id))
	})
}

// SQLite reuses checkpointed frames while a console connection stays open. Reclaim
// the high-water allocation at maintenance time without capping the writer.
func (s *Store) Checkpoint() error {
	var busy, frames, copied int
	if err := s.db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &copied); err != nil {
		return err
	}
	if busy != 0 {
		return lang.Errorf("WAL 정리 대기: 전체 %d프레임 중 %d개 반영", frames, copied)
	}
	return nil
}
