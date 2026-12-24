package store

import (
	"database/sql"
	"slices"

	"github.com/almightie0214/igor-theora/core/lang"
)

// ErrWordGone is why a word can no longer be changed as it stood on the screen.
var ErrWordGone error = lang.Errorf("이미 전달했거나 거두었거나 바뀐 말입니다")

const pendingWords = wordColumns + "WHERE conversation_id=?1 AND (delivery='now' OR ?2 AND delivery='later' AND (?3=0 OR seq<?3)) ORDER BY seq"

// FirstWord is what a conversation began with, whether or not the assistant received it.
func (s *Store) FirstWord(id string) (HumanWord, error) {
	words, err := readRows(s.db, wordColumns+"WHERE conversation_id=? ORDER BY seq LIMIT 1", readWord, id)
	if err != nil || len(words) == 0 {
		return HumanWord{}, err
	}
	return words[0], nil
}

// PendingWords lists words the assistant has not received, in the order they were sent.
func (s *Store) PendingWords(id string) ([]HumanWord, error) {
	return readRows(s.db, pendingWords, readWord, id, true, 0)
}

// TakeWords marks pending words delivered and places them in the conversation at this point, in send order: those that go
// now, and with all the later ones, before the word that the person is changing if there is one. It decides in one
// transaction against what changes a word, so a change either applies before the word is taken or is refused.
func (s *Store) TakeWords(id string, all bool, changing int) ([]HumanWord, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	words, err := readRows(tx, pendingWords, readWord, id, all, changing)
	if err != nil || len(words) == 0 {
		return nil, err
	}
	at := stamp()
	for i, w := range words {
		if _, err := tx.Exec("UPDATE human_words SET delivery='delivered' WHERE conversation_id=? AND seq=?", id, w.Seq); err != nil {
			return nil, err
		}
		if err := conversationEvent(tx, id, "human", "turn", w.Body, at, map[string]int{"seq": w.Seq}); err != nil {
			return nil, err
		}
		words[i].Delivery = "delivered"
	}
	return words, s.commit(tx)
}

// SetWordDelivery changes when a waiting word is delivered, or withdraws it.
func (s *Store) SetWordDelivery(id string, seq int, delivery string) error {
	if delivery != "now" && delivery != "later" && delivery != "withdrawn" {
		return lang.Errorf("알 수 없는 전달 시점")
	}
	return wordChanged(s.exec("UPDATE human_words SET delivery=? WHERE conversation_id=? AND seq=? AND delivery IN ('now','later')", delivery, id, seq))
}

func wordChanged(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		err = ErrWordGone
	}
	return err
}

// SetWordBody changes a waiting word from what the person saw.
func (s *Store) SetWordBody(id string, seq int, was, body string) error {
	return s.write(func(tx *sql.Tx) error {
		if err := wordChanged(tx.Exec("UPDATE human_words SET body=? WHERE conversation_id=? AND seq=? AND body=? AND delivery IN ('now','later')", body, id, seq, was)); err != nil {
			return err
		}
		words, err := readRows(tx, wordColumns+"WHERE conversation_id=? AND seq=?", readWord, id, seq)
		if err == nil && words[0].empty() {
			err = lang.Errorf("말이 비어 있음")
		}
		return err
	})
}

// OrderWords puts waiting words in the order given. Each goes on under the number of the one whose place it takes.
func (s *Store) OrderWords(id string, order []int) error {
	return s.write(func(tx *sql.Tx) error {
		words, err := readRows(tx, wordColumns+"WHERE conversation_id=? AND delivery IN ('now','later') AND seq IN (SELECT value FROM json_each(?)) ORDER BY seq", readWord, id, jsonText{order})
		if err != nil {
			return err
		}
		if len(words) != len(order) || len(words) == 0 {
			return ErrWordGone
		}
		if _, err := tx.Exec("DELETE FROM looking WHERE conversation_id=? AND seq IN (SELECT value FROM json_each(?))", id, jsonText{order}); err != nil {
			return err
		}
		for i, place := range words {
			w := words[slices.IndexFunc(words, func(w HumanWord) bool { return w.Seq == order[i] })]
			_, err := tx.Exec("UPDATE human_words SET body=?,images=?,files=?,delivery=?,recorded_at=? WHERE conversation_id=? AND seq=?",
				w.Body, jsonText{w.Images}, jsonText{w.Files}, w.Delivery, w.RecordedAt, id, place.Seq)
			if err == nil && w.Looking != "" {
				_, err = tx.Exec("INSERT INTO looking(conversation_id,seq,body) VALUES(?,?,?)", id, place.Seq, w.Looking)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
