package conversation

import (
	"database/sql"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const (
	// lookAgain is the longest that the alarm sleeps. On Linux a timer does not count while the PC sleeps, and anywhere a
	// person can set the clock.
	lookAgain = 5 * time.Minute
	// tooLate is how long after its time something may still go by itself. Hours later it may not be what the person wanted.
	tooLate = 10 * time.Minute
)

// When is when a word goes: as soon as the assistant can hear it, at the end of the turn at work, or at a time.
type When struct {
	Later bool   `json:"later"`
	At    string `json:"at"`
}

func (t When) set(w *store.HumanWord) error {
	if t.Later {
		w.Delivery = "later"
	}
	if t.At == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339, t.At)
	if err != nil {
		return lang.Errorf("보낼 때가 올바르지 않습니다")
	}
	if !time.Now().Before(at) {
		return lang.Errorf("이미 지난 때입니다")
	}
	w.Delivery, w.At = "later", store.Timed(at)
	return nil
}

// SetTime has a waiting word go at another time.
func (e *Engine) SetTime(id string, seq int, at string) error {
	var w store.HumanWord
	if err := (When{At: at}).set(&w); err != nil {
		return err
	}
	if err := e.Store.SetWordTime(id, seq, w.At); err != nil {
		return err
	}
	return e.waits(id)
}

// waits tells the screens that other words wait than before, or for another time.
func (e *Engine) waits(id string) error {
	e.Listed(id)
	return e.Attend(id)
}

// came reports that the time is here. answer is no time.
func came(until string) bool {
	at, err := time.Parse(time.RFC3339, until)
	return err == nil && !time.Now().Before(at)
}

// wind sets the alarm again after something other than what the lists show changed what may go.
func (e *Engine) wind() {
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	e.setAlarm(0)
}

// setAlarm has the alarm ring at the next time at which something goes or comes back by itself, but not before the wait is
// over. There is one alarm for all. Callers hold attentionMu.
func (e *Engine) setAlarm(wait time.Duration) {
	if e.alarm != nil {
		e.alarm.Stop()
	}
	var next time.Time
	for id, a := range e.attention {
		if a.Goes != "" && !e.mayGo(id) {
			a.Goes = ""
		}
		for _, until := range []string{a.Until, a.Goes} {
			if at, err := time.Parse(time.RFC3339, until); err == nil && (next.IsZero() || at.Before(next)) {
				next = at
			}
		}
	}
	if next.IsZero() {
		return
	}
	e.alarm = time.AfterFunc(min(max(time.Until(next), wait), lookAgain), func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.ctx.Err() == nil {
			e.wg.Go(e.ring)
		}
	})
}

// mayGo tells whether something of the conversation can go by itself: not while it is moved, or while the person changes a
// word of it. What ends that sets the alarm again.
func (e *Engine) mayGo(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mayGoLocked(id)
}

func (e *Engine) mayGoLocked(id string) bool {
	_, halted := e.halted[id]
	e.rewording.Lock()
	defer e.rewording.Unlock()
	return e.chatModels != nil && !halted && e.rewording.first(id) == 0
}

// ring does what is due. It looks at the clock and at what the lists show, and reads nothing before a time has come. What
// fails is told and tried again later.
func (e *Engine) ring() {
	var wait time.Duration
	for id, a := range e.Attentions() {
		goes := came(a.Goes) && e.mayGo(id)
		if !goes && !came(a.Until) {
			continue
		}
		var err error
		if goes {
			if err = e.sendDue(id); err == nil {
				err = e.waits(id)
			}
		} else {
			err = e.Attend(id)
		}
		if err != nil && e.ctx.Err() == nil {
			wait = lookAgain
			e.Report(lang.Textf("%s: 정한 때에 할 일을 하지 못함", id), err)
		}
	}
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	e.setAlarm(wait)
}

// sendDue has the words go whose time came: to an assistant at rest now, and otherwise at the end of its turn, for they
// close no question that the person has not answered.
func (e *Engine) sendDue(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx.Err() != nil || !e.mayGoLocked(id) {
		return e.ctx.Err()
	}
	c, err := e.Store.Conversation(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	delivery := "now"
	l := e.active[id]
	if l != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		if !l.idle || l.pending != nil {
			delivery = "later"
		}
	}
	now := time.Now()
	going, err := e.Store.SendDue(id, delivery, now, now.Add(-tooLate))
	if err == nil && going > 0 && (l == nil || l.pending == nil) {
		e.wakeLocked(c)
	}
	return err
}
