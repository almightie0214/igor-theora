package conversation

import (
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// changeStays is how long a waiting word stays put after the person's screen last told that they are changing it. The
// screen gives up earlier, when they have typed nothing for a minute.
const changeStays = 75 * time.Second

// rewording keeps the waiting words that the person is changing from going. It is held while words are taken.
type rewording struct {
	sync.Mutex
	words map[waitingWord]*time.Timer // what lets go of each
}

type waitingWord struct {
	conversation string
	seq          int
}

// first is the first of the words of a conversation that the person is changing, 0 for none. Callers hold the lock.
func (r *rewording) first(id string) int {
	first := 0
	for w := range r.words {
		if w.conversation == id && (first == 0 || w.seq < first) {
			first = w.seq
		}
	}
	return first
}

// stay keeps a word, or lets go of it, and tells whether it was kept. Callers hold the lock.
func (r *rewording) stay(w waitingWord, timer *time.Timer) bool {
	was := r.words[w]
	if was != nil {
		was.Stop()
		delete(r.words, w)
	}
	if timer != nil {
		if r.words == nil {
			r.words = map[waitingWord]*time.Timer{}
		}
		r.words[w] = timer
	}
	return was != nil
}

// ErrWordsChanging is why waiting words cannot change places.
var ErrWordsChanging error = lang.Errorf("다른 화면에서 고치고 있는 말이 있습니다. 다 고친 뒤에 옮기세요")

// KeepWord keeps a waiting word from going while the person changes it, and those after it that go at the end of the turn.
// It goes at the end of the turn from then on. When nobody asks again for a while it is let go as it is.
func (e *Engine) KeepWord(id string, seq int) error {
	e.rewording.Lock()
	defer e.rewording.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	w := waitingWord{id, seq}
	if _, err := e.Store.SetWordDelivery(id, seq, "later"); err != nil {
		e.rewording.stay(w, nil)
		return err
	}
	var timer *time.Timer
	timer = time.AfterFunc(changeStays, func() {
		e.rewording.Lock()
		mine := e.rewording.words[w] == timer
		if mine {
			e.rewording.stay(w, nil)
		}
		e.rewording.Unlock()
		if mine {
			e.goOnWithWords(id)
		}
	})
	e.rewording.stay(w, timer)
	return nil
}

// LetWordGo ends the change of a waiting word, with what it says now unless the person left it as it was.
func (e *Engine) LetWordGo(id string, seq int, was, text string) error {
	e.rewording.Lock()
	var err error
	if text != was {
		err = e.reword(id, seq, was, text)
	}
	kept := e.rewording.stay(waitingWord{id, seq}, nil)
	e.rewording.Unlock()
	if kept {
		e.goOnWithWords(id)
	}
	return err
}

// reword changes a waiting word from what the person saw. Comments that stand before it in their language stay, and text is
// what comes after them.
func (e *Engine) reword(id string, seq int, was, text string) error {
	w, err := e.Store.HumanWord(id, seq)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrWordGone
	}
	if err != nil {
		return err
	}
	if seen, again := e.shown(w.Body, w.Comments); again != nil {
		if seen != was {
			return store.ErrWordGone
		}
		was, text = w.Body, withComments(lang.Korean, again.Comments, text)
	}
	return e.Store.SetWordBody(id, seq, was, text)
}

// goOnWithWords has a session at rest take what waited for the person. One that is not there leaves it waiting, as before,
// unless its time came.
func (e *Engine) goOnWithWords(id string) {
	e.mu.Lock()
	if e.ctx.Err() == nil && e.active[id] != nil {
		e.wakeLocked(store.Conversation{ID: id})
	}
	e.mu.Unlock()
	e.wind()
}

// OrderWords puts waiting words in the order given.
func (e *Engine) OrderWords(id string, order []int) error {
	e.rewording.Lock()
	defer e.rewording.Unlock()
	if e.rewording.first(id) != 0 {
		return ErrWordsChanging
	}
	return e.Store.OrderWords(id, order)
}

// SetDelivery changes when a waiting word goes, or withdraws it.
func (e *Engine) SetDelivery(id string, seq int, delivery string) error {
	if err := e.setDelivery(id, seq, delivery); err != nil {
		return err
	}
	return e.waits(id)
}

func (e *Engine) setDelivery(id string, seq int, delivery string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	goes, err := e.Store.SetWordDelivery(id, seq, delivery)
	if err != nil || delivery == "later" {
		return err
	}
	e.rewording.Lock()
	kept := e.rewording.stay(waitingWord{id, seq}, nil)
	e.rewording.Unlock()
	if delivery == "now" {
		if err := e.closeAskWithWords(id, goes); err != nil {
			return err
		}
	} else if !kept || e.active[id] == nil {
		return nil
	}
	c, err := e.Store.Conversation(id)
	if err == nil {
		e.wakeLocked(c)
	}
	return err
}
