package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

type itemTable struct{ name, owner string }

func itemTables(id string) []itemTable {
	if strings.HasPrefix(id, "C-") {
		return []itemTable{{"conversations", "id"}, {"human_words", "conversation_id"}, {"looking", "conversation_id"}, {"word_comments", "conversation_id"}, {"pins", "conversation_id"}, {"snoozes", "conversation_id"}, {"timed", "conversation_id"}, {"labeled", "conversation_id"}, {"orders", "conversation_id"}, {"drafts", "conversation_id"}, {"todos", "conversation_id"}, {"events", "conversation_id"}, {"stars", "conversation_id"}, {"rewound", "conversation_id"}, {"forks", "conversation_id"}, {"planning", "conversation_id"}, {"left_out", "conversation_id"}, {"worktrees", "conversation_id"}, {"scheduled", "conversation_id"}, {"usage", "conversation_id"}}
	}
	return []itemTable{{"tasks", "id"}, {"rounds", "task_id"}, {"pieces", "task_id"}, {"piece_rounds", "task_id"}, {"sessions", "task_id"}, {"handoffs", "task_id"},
		{"decisions", "task_id"}, {"events", "task_id"}, {"messages", "task_id"}, {"landings", "task_id"}, {"usage", "task_id"}}
}

type archiveRow struct {
	Table  string         `json:"table"`
	Values map[string]any `json:"values"`
}

type archiveRows struct {
	tx    *sql.Tx
	id    string
	calls *archivedCalls
}

// The same selection is exported, rechecked, and finally removed. Side questions go
// away with their parent, but the calls they made belong to it.
func (t itemTable) selection() string {
	if t.name == "usage" && t.owner == "conversation_id" {
		return "conversation_id=?1 OR conversation_id IN (" + sidesOf + ")"
	}
	return t.owner + "=?1"
}

type countedWriter struct {
	w io.Writer
	n int64
}

func (c *countedWriter) Write(data []byte) (int, error) {
	n, err := c.w.Write(data)
	c.n += int64(n)
	return n, err
}

func (a archiveRows) WriteTo(w io.Writer) (int64, error) {
	out := countedWriter{w: w}
	enc := json.NewEncoder(&out)
	for _, table := range itemTables(a.id) {
		if err := a.exportTable(table, enc); err != nil {
			return out.n, fmt.Errorf("%s: %w", table.name, err)
		}
	}
	return out.n, nil
}

func (a archiveRows) exportTable(t itemTable, enc *json.Encoder) error {
	rows, err := a.tx.Query("SELECT * FROM "+t.name+" WHERE "+t.selection()+" ORDER BY rowid", a.id)
	if err != nil {
		return err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return err
	}
	values, ptrs := make([]any, len(names)), make([]any, len(names))
	for i := range values {
		ptrs[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := archiveRow{Table: t.name, Values: make(map[string]any, len(names))}
		for i, name := range names {
			row.Values[name] = values[i]
		}
		if t.name == "usage" {
			if row.Values[t.owner] != a.id {
				row.Values[t.owner], row.Values["role"] = a.id, "side"
			}
			if a.calls != nil {
				a.calls.add(row)
			}
		}
		if err := enc.Encode(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

type archiveSnapshot struct {
	db     *sql.DB
	item   ArchiveItem
	digest []byte
	calls  archivedCalls
}

// Keep the read transaction only while streaming the database rows. The file they go to
// is synced and read again before the write transaction.
func (a *archiveSnapshot) WriteTo(w io.Writer) (int64, error) {
	tx, err := a.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := unchangedItem(tx, a.item); err != nil {
		return 0, err
	}
	hash := sha256.New()
	a.calls = archivedCalls{}
	n, err := (archiveRows{tx, a.item.ID, &a.calls}).WriteTo(io.MultiWriter(w, hash))
	if err == nil {
		a.digest = hash.Sum(nil)
	}
	return n, err
}

func unchangedItem(tx *sql.Tx, item ArchiveItem) error {
	var current ArchiveItem
	if err := scanItem(tx.QueryRow(retentionSQL+" WHERE i.id=?", item.ID), &current); err != nil {
		return err
	}
	if current.ArchivedAt != "" || current != item {
		return lang.Errorf("%s 보관 중 상태가 바뀜", item.ID)
	}
	return nil
}

// Left is what of an archived conversation can still be told without its archive.
type Left struct {
	Said    []Said // is found
	Changes int    // files that were not committed, which only the archive has now
}

// ErrPersonLeft is that the person left something in an item, which nothing but they themselves may put away.
var ErrPersonLeft = errors.New("the person left something there")

// CheckLeft finds it: words that nobody answered, that wait for a time or that they have not sent, and a time at which the
// conversation goes on or comes back.
func (s *Store) CheckLeft(id string) error { return checkLeft(s.db, id) }

func checkLeft(db queryer, id string) error {
	left, err := readRows(db, `SELECT 1 FROM human_words WHERE conversation_id=?1 AND delivery IN ('now','later') UNION ALL SELECT 1 FROM timed WHERE conversation_id=?1
 UNION ALL SELECT 1 FROM drafts WHERE conversation_id=?1 AND place<>'erased' UNION ALL SELECT 1 FROM snoozes WHERE conversation_id=?1 LIMIT 1`, func(r *sql.Rows, one *int) error { return r.Scan(one) }, id)
	if err == nil && len(left) > 0 {
		err = ErrPersonLeft
	}
	return err
}

// ArchiveRows moves the rows of an item into a file, which save writes. The item is archived from then on, and Packed tells
// when its pack is there. Of one that is archived by itself it looks for what the person left until the end.
func (s *Store) ArchiveRows(item ArchiveItem, left Left, automatic bool, save func(io.WriterTo) error) error {
	snapshot := archiveSnapshot{db: s.db, item: item}
	if err := save(&snapshot); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx) error {
		if err := unchangedItem(tx, item); err != nil {
			return err
		}
		// A read receipt, pending word edit or another writer may have changed
		// rows without changing the item's last-opened time.
		hash := sha256.New()
		if _, err := (archiveRows{tx, item.ID, nil}).WriteTo(hash); err != nil {
			return err
		}
		if !bytes.Equal(hash.Sum(nil), snapshot.digest) {
			return lang.Errorf("%s 보관 중 자료가 바뀜", item.ID)
		}
		if automatic {
			if err := checkLeft(tx, item.ID); err != nil {
				return err
			}
		}
		// The list keeps showing an archived Task under its conversation, and an archived
		// conversation with its Task, so the link stays here once the item's own row is gone.
		if _, err := tx.Exec(`UPDATE item_lifetimes SET linked_item=coalesce((SELECT origin_conversation FROM tasks WHERE id=?1),
 (SELECT task_id FROM conversations WHERE id=?1)) WHERE id=?1`, item.ID); err != nil {
			return err
		}
		if err := keepSaid(tx, item.ID, left.Said); err != nil {
			return err
		}
		if left.Changes > 0 {
			if _, err := tx.Exec("INSERT INTO archived_changes(conversation_id,files) VALUES(?,?)", item.ID, left.Changes); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO archived_usage(item,calls) VALUES(?,?)", item.ID, jsonText{snapshot.calls}); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE schedule_runs AS r SET reason=coalesce(`+lastExceptions("r.item")+`,'') WHERE item=? AND result='landed'`, item.ID); err != nil {
			return err
		}
		for _, t := range slices.Backward(itemTables(item.ID)) {
			if _, err := tx.Exec("DELETE FROM "+t.name+" WHERE "+t.selection(), item.ID); err != nil {
				return err
			}
		}
		// Do not reattach a question if the person reopens the parent before cleanup runs.
		if _, err := tx.Exec("UPDATE forks SET origin_conversation=NULL WHERE conversation_id IN ("+sidesOf+")", item.ID); err != nil {
			return err
		}
		return changedOne(tx.Exec("UPDATE item_lifetimes SET archived_at=?,repo=?,title=?,status=? WHERE landing_pending=0 AND id=?", stamp(), item.Repo, item.Title, item.Status, item.ID))
	})
}

// Packed tells that the pack of an archived item holds all of it.
func (s *Store) Packed(id, hash string) error {
	return changedOne(s.exec("UPDATE item_lifetimes SET pack_hash=? WHERE id=? AND archived_at IS NOT NULL AND pack_hash IS NULL", hash, id))
}

func (s *Store) RestoreRows(id string, in io.Reader) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec("UPDATE item_lifetimes SET archived_at=NULL,pack_hash=NULL,opened_at=?,repo=NULL,title=NULL,status=NULL,linked_item=NULL WHERE id=?", stamp(), id)); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM archived_usage WHERE item=?", id); err != nil {
			return err
		}
		for _, table := range []string{"archived_texts", "archived_changes"} {
			if _, err := tx.Exec("DELETE FROM "+table+" WHERE conversation_id=?", id); err != nil {
				return err
			}
		}
		columns := make(map[string][]string)
		if err := readArchiveRows(id, in, func(row archiveRow) error {
			return restoreRow(tx, row, columns)
		}); err != nil {
			return err
		}
		return rejoin(tx, id)
	})
}

func readArchiveRows(id string, in io.Reader, visit func(archiveRow) error) error {
	dec := json.NewDecoder(in)
	dec.UseNumber()
	tables := itemTables(id)
	hasRoot := false
	for {
		var row archiveRow
		err := dec.Decode(&row)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		index := slices.IndexFunc(tables, func(t itemTable) bool { return t.name == row.Table })
		if index < 0 || row.Values[tables[index].owner] != id {
			return lang.Errorf("%s 보관 자료의 소속이 다름: %s", id, row.Table)
		}
		// Older usage rows have no source. Keep NULL distinct from an explicit false.
		if row.Table == "usage" {
			if _, ok := row.Values["host_cli"]; !ok {
				row.Values["host_cli"] = nil
			}
		}
		if err := visit(row); err != nil {
			return fmt.Errorf("%s: %w", row.Table, err)
		}
		hasRoot = hasRoot || index == 0
	}
	if !hasRoot {
		return lang.Errorf("%s 보관 파일에 본문 행이 없음", id)
	}
	return nil
}

func restoreRow(tx *sql.Tx, row archiveRow, columns map[string][]string) error {
	cols := columns[row.Table]
	if cols == nil {
		var err error
		cols, err = readRows(tx, "SELECT name FROM pragma_table_info(?) ORDER BY cid", func(r *sql.Rows, v *string) error { return r.Scan(v) }, row.Table)
		if err != nil {
			return err
		}
		columns[row.Table] = cols
	}
	if len(row.Values) != len(cols) {
		return lang.Errorf("보관된 열의 수가 다름")
	}
	args := make([]any, len(cols))
	marks := make([]string, len(cols))
	for i, name := range cols {
		value, ok := row.Values[name]
		if !ok {
			return lang.Errorf("보관 파일에 %s 열이 없음", name)
		}
		args[i], marks[i] = value, "?"
		// The linked item may have been permanently deleted since this archive was written.
		if name == "origin_conversation" || (row.Table == "messages" && name == "conversation_id") || (row.Table == "conversations" && name == "task_id") {
			marks[i] = "(SELECT id FROM item_lifetimes WHERE id=?)"
		}
	}
	if row.Table == "orders" { // The others were put in order without it since: it goes before the one now in its place.
		if _, err := tx.Exec("UPDATE orders SET place=place+1 WHERE place>=?", row.Values["place"]); err != nil {
			return err
		}
	}
	query := "INSERT INTO " + row.Table + " SELECT " + strings.Join(marks, ",")
	if row.Table == "labeled" { // The label may be gone since.
		query += " WHERE EXISTS(SELECT 1 FROM labels WHERE id=?)"
		args = append(args, row.Values["label_id"])
	}
	_, err := tx.Exec(query, args...)
	return err
}
