package studio

import (
	"context"
	"database/sql"
	"errors"
	"unicode/utf8"
)

type Visibility string

const (
	Private         Visibility = "private"
	Shared          Visibility = "shared"
	MaxEntryBytes              = 16 * 1024
	MaxQueryEntries            = 100
)

type AppendCommand struct {
	Lane       LaneRef
	Command    string
	Visibility Visibility
	Body       string
}

type Entry struct {
	Sequence   int64
	Lane       LaneID
	Command    string
	Visibility Visibility
	Body       string
}

type JournalQuery struct {
	Lane  LaneRef
	After int64
	Limit int
}

// Append atomically records an immutable event or returns its exact replay receipt.
// Sharing requires an explicit value; omitted visibility fails closed.
func (s *Store) Append(ctx context.Context, c AppendCommand) (out Entry, err error) {
	if !validKey(c.Command) || (c.Visibility != Private && c.Visibility != Shared) {
		return out, errors.New("invalid journal command or visibility")
	}
	if len(c.Body) == 0 || len(c.Body) > MaxEntryBytes || !utf8.ValidString(c.Body) {
		return out, errors.New("invalid journal body")
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkLane(ctx, tx, c.Lane); e != nil {
			return e
		}
		out = Entry{Lane: c.Lane.ID, Command: c.Command, Visibility: c.Visibility, Body: c.Body}
		var visibility Visibility
		var body string
		e := tx.QueryRowContext(ctx, `SELECT sequence,visibility,body FROM studio_journal WHERE lane=? AND command=?`, c.Lane.ID, c.Command).Scan(&out.Sequence, &visibility, &body)
		if e == nil {
			if visibility != c.Visibility || body != c.Body {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		result, e := tx.ExecContext(ctx, `INSERT INTO studio_journal(lane,command,visibility,body) VALUES(?,?,?,?)`, c.Lane.ID, c.Command, c.Visibility, c.Body)
		if e != nil {
			return e
		}
		out.Sequence, e = result.LastInsertId()
		return e
	})
	if err != nil {
		return Entry{}, err
	}
	return out, nil
}

// Query returns only this Lane's private events and its Room's explicit shared
// events. SQL filters before LIMIT, so hidden events never enter Agent input.
// After is the last returned sequence; each page is bounded to 1.6 MiB of bodies.
func (s *Store) Query(ctx context.Context, q JournalQuery) (out []Entry, err error) {
	if q.After < 0 || q.Limit < 1 || q.Limit > MaxQueryEntries {
		return nil, errors.New("invalid journal page bounds")
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkLane(ctx, tx, q.Lane); e != nil {
			return e
		}
		rows, e := tx.QueryContext(ctx, `SELECT j.sequence,j.lane,j.command,j.visibility,j.body
 FROM studio_journal j JOIN studio_lanes l ON l.id=j.lane
 WHERE l.room=? AND (j.lane=? OR j.visibility='shared') AND j.sequence>?
 ORDER BY j.sequence LIMIT ?`, q.Lane.Room.ID, q.Lane.ID, q.After, q.Limit)
		if e != nil {
			return e
		}
		defer rows.Close()
		out = []Entry{}
		for rows.Next() {
			var entry Entry
			if e = rows.Scan(&entry.Sequence, &entry.Lane, &entry.Command, &entry.Visibility, &entry.Body); e != nil {
				return e
			}
			out = append(out, entry)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
