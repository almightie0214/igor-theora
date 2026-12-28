package store

import (
	"database/sql"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// untimed keeps to the words that go as soon as the assistant can hear them.
const untimed = "NOT EXISTS(SELECT 1 FROM timed t WHERE t.conversation_id=human_words.conversation_id AND t.seq=human_words.seq)"

// Timed writes a time the way the store orders it.
func Timed(at time.Time) string { return at.UTC().Format(time.RFC3339) }

func setTime(tx *sql.Tx, id string, seq int, at string) error {
	_, err := tx.Exec("INSERT OR REPLACE INTO timed(conversation_id,seq,at) VALUES(?,?,?)", id, seq, at)
	return err
}

// SetWordTime has a waiting word go at a time.
func (s *Store) SetWordTime(id string, seq int, at string) error {
	return s.write(func(tx *sql.Tx) error {
		if err := wordChanged(tx.Exec("UPDATE human_words SET delivery='later' WHERE conversation_id=? AND seq=? AND delivery IN ('now','later')", id, seq)); err != nil {
			return err
		}
		return setTime(tx, id, seq, at)
	})
}

// untime takes the time off a word. One that goes gets the number after all others, for what was said while it waited was
// heard before it.
func untime(tx *sql.Tx, id string, seq int, goes bool) (int, error) {
	res, err := tx.Exec("DELETE FROM timed WHERE conversation_id=? AND seq=?", id, seq)
	if err != nil {
		return seq, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 || !goes {
		return seq, err
	}
	var last int
	if err := tx.QueryRow("SELECT max(seq) FROM human_words WHERE conversation_id=?", id).Scan(&last); err != nil || last == seq {
		return seq, err
	}
	for _, table := range []string{"human_words", "looking", "word_comments"} {
		if _, err := tx.Exec("UPDATE "+table+" SET seq=? WHERE conversation_id=? AND seq=?", last+1, id, seq); err != nil {
			return seq, err
		}
	}
	return last + 1, nil
}

// SetResume has a turn that stopped go on by itself at a time, or without one no more. In timed it is the word 0.
func (s *Store) SetResume(id, at string) error {
	return s.write(func(tx *sql.Tx) error {
		if at != "" {
			return setTime(tx, id, 0, at)
		}
		_, err := tx.Exec("DELETE FROM timed WHERE conversation_id=? AND seq=0", id)
		return err
	})
}

// SendDue has the words go whose time came, now or at the end of the turn, and gives how many. Those from before tooLate
// stay, and the conversation tells that they missed their time.
func (s *Store) SendDue(id, delivery string, now, tooLate time.Time) (going int, err error) {
	if delivery != "now" && delivery != "later" {
		return 0, lang.Errorf("알 수 없는 전달 시점")
	}
	err = s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE timed SET missed=1 WHERE conversation_id=? AND at<? AND seq<>0 AND NOT missed", id, Timed(tooLate)); err != nil {
			return err
		}
		due, err := readRows(tx, "SELECT seq FROM timed WHERE conversation_id=? AND at<=? AND seq<>0 AND NOT missed ORDER BY at,seq", func(r *sql.Rows, seq *int) error { return r.Scan(seq) }, id, Timed(now))
		if err != nil {
			return err
		}
		for _, seq := range due {
			if seq, err = untime(tx, id, seq, true); err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE human_words SET delivery=? WHERE conversation_id=? AND seq=?", delivery, id, seq); err != nil {
				return err
			}
			if err := afterAlone(tx, id, seq); err != nil {
				return err
			}
		}
		going = len(due)
		return nil
	})
	return going, err
}

// GoOnDue ends the wait of a turn that was to go on at a time. It goes on with what was said since it stopped, or, when it
// missed its time, waits for the person again.
func (s *Store) GoOnDue(id string, missed bool) error {
	return s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM timed WHERE conversation_id=? AND seq=0", id); err != nil {
			return err
		}
		if missed {
			return unsee(tx, []string{id})
		}
		_, err := tx.Exec("UPDATE human_words SET delivery='now' WHERE conversation_id=?1 AND delivery='later' AND recorded_at>(SELECT max(recorded_at) FROM events WHERE conversation_id=?1 AND kind='status') AND "+untimed, id)
		return err
	})
}
